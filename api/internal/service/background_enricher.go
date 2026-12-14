package service

import (
	"context"
	"errors"
	"log"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

// EnricherConfig configures the continuous background pipelines for face
// detection, face-to-person auto-mapping, and AI/EXIF auto-tagging.
type EnricherConfig struct {
	WarmupDelay   time.Duration
	FaceInterval  time.Duration
	MatchInterval time.Duration
	MetaInterval  time.Duration
	FaceBatchSize int
	MetaBatchSize int
	TaskTimeout   time.Duration
}

// BackgroundEnricher continuously ensures all library photos undergo:
//  1. Face detection (detect_faces + face_scanned tracking)
//  2. Auto-mapping of unidentified detected faces against enrolled references
//  3. AI scene tagging + EXIF metadata extraction
type BackgroundEnricher struct {
	repo  repository.Repository
	faces *FaceService
	tags  *PhotoTagService
	spam  *SpamService
	cfg   EnricherConfig
}

// SetSpamService attaches an optional SpamService to run periodic automated
// spam classification alongside face detection and AI metadata enrichment.
func (e *BackgroundEnricher) SetSpamService(s *SpamService) {
	if e != nil {
		e.spam = s
	}
}

// NewBackgroundEnricher constructs a BackgroundEnricher with sensible defaults.
func NewBackgroundEnricher(repo repository.Repository, faces *FaceService, tags *PhotoTagService, cfg EnricherConfig) *BackgroundEnricher {
	if cfg.WarmupDelay < 0 {
		cfg.WarmupDelay = 0
	} else if cfg.WarmupDelay == 0 {
		cfg.WarmupDelay = 2 * time.Second
	}
	if cfg.FaceInterval <= 0 {
		cfg.FaceInterval = 5 * time.Second
	}
	if cfg.MatchInterval <= 0 {
		cfg.MatchInterval = 15 * time.Second
	}
	if cfg.MetaInterval <= 0 {
		cfg.MetaInterval = 5 * time.Second
	}
	if cfg.FaceBatchSize <= 0 {
		cfg.FaceBatchSize = 4
	}
	if cfg.MetaBatchSize <= 0 {
		cfg.MetaBatchSize = 1
	}
	if cfg.TaskTimeout <= 0 {
		cfg.TaskTimeout = 60 * time.Second
	}
	return &BackgroundEnricher{
		repo:  repo,
		faces: faces,
		tags:  tags,
		cfg:   cfg,
	}
}

// Run launches the background face-detection, face-matching, and AI-tagging
// loops and blocks until ctx is cancelled.
func (e *BackgroundEnricher) Run(ctx context.Context) {
	if e == nil || e.repo == nil {
		return
	}
	if e.cfg.WarmupDelay > 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(e.cfg.WarmupDelay):
		}
	}

	log.Printf("[enricher] background pipelines started (faces=%s match=%s tags=%s)",
		e.cfg.FaceInterval, e.cfg.MatchInterval, e.cfg.MetaInterval)

	var wg sync.WaitGroup
	if e.faces != nil {
		wg.Add(2)
		go func() {
			defer wg.Done()
			e.runFaceLoop(ctx)
		}()
		go func() {
			defer wg.Done()
			e.runMatchLoop(ctx)
		}()
	}
	if e.tags != nil {
		if consolidated, err := e.tags.ConsolidateLibraryTags(ctx); err != nil {
			log.Printf("[enricher] tag consolidation skipped: %v", err)
		} else if consolidated > 0 {
			log.Printf("[enricher] consolidated AI tags on %d existing photo(s)", consolidated)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.runMetadataLoop(ctx)
		}()
	}
	if e.spam != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.runSpamLoop(ctx)
		}()
	}
	wg.Wait()
	log.Println("[enricher] background pipelines stopped")
}

func (e *BackgroundEnricher) runSpamLoop(ctx context.Context) {
	sweep := func() {
		sctx, cancel := context.WithTimeout(ctx, e.cfg.TaskTimeout)
		defer cancel()
		if changed, err := e.spam.ScanAllUsers(sctx); err == nil && changed > 0 {
			log.Printf("[enricher] spam classifier updated %d photo(s)", changed)
		}
	}
	sweep()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}

func (e *BackgroundEnricher) runFaceLoop(ctx context.Context) {
	for {
		processed := e.processFaceBatch(ctx)
		wait := e.cfg.FaceInterval
		if processed >= e.cfg.FaceBatchSize {
			// Drain backlog steadily while yielding briefly between batches so
			// interactive requests are never starved.
			wait = 250 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (e *BackgroundEnricher) runMatchLoop(ctx context.Context) {
	for {
		e.processMatchPass(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(e.cfg.MatchInterval):
		}
	}
}

func (e *BackgroundEnricher) runMetadataLoop(ctx context.Context) {
	for {
		processed := e.processMetadataBatch(ctx)
		wait := e.cfg.MetaInterval
		if processed >= e.cfg.MetaBatchSize {
			wait = 350 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (e *BackgroundEnricher) processFaceBatch(ctx context.Context) int {
	photos, err := e.repo.ListPhotosNeedingFaceScan(ctx, e.cfg.FaceBatchSize)
	if err != nil || len(photos) == 0 {
		return 0
	}
	processed := 0
	totalDetections := 0
	totalAutoTagged := 0
	usersTouched := map[uuid.UUID]struct{}{}

	for _, ph := range photos {
		if ctx.Err() != nil {
			break
		}
		tctx, cancel := context.WithTimeout(ctx, e.cfg.TaskTimeout)
		res, aerr := e.faces.AutotagPhoto(tctx, ph.UserID, ph.ID)
		cancel()
		if aerr != nil {
			if errors.Is(aerr, os.ErrNotExist) {
				_ = e.repo.MarkPhotoFaceScanned(ctx, ph.ID)
			}
			continue
		}
		processed++
		if res != nil {
			totalDetections += res.Detections
			totalAutoTagged += res.AutoTagged
			if res.Unidentified > 0 {
				usersTouched[ph.UserID] = struct{}{}
			}
		}
	}

	if processed > 0 && (totalDetections > 0 || totalAutoTagged > 0) {
		log.Printf("[enricher] face scan batch: photos=%d faces=%d auto_tagged=%d",
			processed, totalDetections, totalAutoTagged)
	}
	for uid := range usersTouched {
		if ctx.Err() != nil {
			break
		}
		mctx, cancel := context.WithTimeout(ctx, e.cfg.TaskTimeout)
		if matched, merr := e.faces.MatchUnidentifiedFaces(mctx, uid); merr == nil && matched > 0 {
			log.Printf("[enricher] auto-mapped %d face(s) for user %s", matched, uid)
		}
		cancel()
	}
	return processed
}

func (e *BackgroundEnricher) processMatchPass(ctx context.Context) int {
	users, err := e.repo.ListUsersWithFaceMatchBacklog(ctx)
	if err != nil || len(users) == 0 {
		return 0
	}
	totalMatched := 0
	for _, uid := range users {
		if ctx.Err() != nil {
			break
		}
		tctx, cancel := context.WithTimeout(ctx, e.cfg.TaskTimeout)
		matched, merr := e.faces.MatchUnidentifiedFaces(tctx, uid)
		cancel()
		if merr == nil && matched > 0 {
			totalMatched += matched
			log.Printf("[enricher] auto-mapped %d unidentified face(s) for user %s", matched, uid)
		}
	}
	return totalMatched
}

func (e *BackgroundEnricher) processMetadataBatch(ctx context.Context) int {
	photos, err := e.repo.ListPhotosNeedingMetadataBatch(ctx, e.cfg.MetaBatchSize)
	if err != nil || len(photos) == 0 {
		return 0
	}
	completed := 0
	for _, ph := range photos {
		if ctx.Err() != nil {
			break
		}
		tctx, cancel := context.WithTimeout(ctx, e.cfg.TaskTimeout)
		perr := e.tags.ProcessMetadata(tctx, ph.ID, true)
		cancel()
		if perr == nil {
			updated, gerr := e.repo.GetPhotoByID(ctx, ph.ID)
			if gerr == nil && updated != nil && updated.Status == "completed" {
				completed++
			}
		} else if errors.Is(perr, os.ErrNotExist) {
			e.markPhotoFailed(ctx, ph)
		}
	}
	if completed > 0 {
		log.Printf("[enricher] auto-tagged metadata for %d photo(s)", completed)
	}
	return completed
}

func (e *BackgroundEnricher) markPhotoFailed(ctx context.Context, ph *domain.Photo) {
	if ph == nil {
		return
	}
	ph.Status = "failed"
	ph.UpdatedAt = time.Now()
	_ = e.repo.UpdatePhotoMetadata(ctx, ph)
}
