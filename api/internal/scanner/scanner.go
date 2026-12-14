// Package scanner indexes a photo library folder in place. For each image it
// finds, it creates a database reference (no bytes are copied) pointing at the
// file on the read-only library mount, then runs automatic face-detection /
// auto-tagging on it. A recurring ticker re-scans so newly added photos are
// picked up; already-indexed files are skipped. The library folder is mounted
// read-only, so the scanner never modifies, moves, or copies the user's files.
package scanner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/exif"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/service"
	"photobooth-api/pkg/storage"
)

// imageExts are the file extensions the scanner treats as candidate media (photos and videos).
var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".mp4": true, ".m4v": true, ".mov": true, ".webm": true, ".mkv": true, ".3gp": true, ".avi": true,
}

// Config configures the library scanner.
type Config struct {
	// LibraryRoot is the container path of the read-only library mount that is
	// walked and referenced in place (e.g. /library). It must also be set as the
	// filesystem manager's LibraryRoot so serving/auto-tag resolve these paths.
	LibraryRoot string
	// StorageRoot is the container path where uploaded and edited photos are
	// stored (e.g. /data/storage). When LibraryRoot and StorageRoot point to the
	// same underlying host folder, files already recorded under StorageRoot are
	// skipped by the library scanner so uploads are never double-indexed.
	StorageRoot string
	// IsStorageInFlight optionally reports whether a candidate StorageRoot path
	// is currently being uploaded/processed before its database record is created.
	IsStorageInFlight func(storagePath string) bool
	// Interval is how often the library is rescanned as a safety fallback.
	Interval time.Duration
	// WatchInterval controls how often the filesystem fingerprint poll checks
	// for changes when host-to-container inotify events are delayed or dropped.
	WatchInterval time.Duration
	// WatchDebounce coalesces bursts of filesystem events into a single scan.
	WatchDebounce time.Duration
	// Username is the account that owns indexed photos.
	Username string
	// Password is used only when the account is first created.
	Password string
	// Album is the (created if missing) album that indexed photos are filed into.
	Album string
	// ForceMetadata determines if metadata is overwritten even if it already exists.
	ForceMetadata bool
}

// ErrAlreadyScanning is returned when a scan is already running.
var ErrAlreadyScanning = errors.New("scan already running")

// ScanResult is the acknowledgement returned by ScanNow; the scan itself runs
// in the background and logs its counts.
type ScanResult struct {
	JobID          uuid.UUID `json:"job_id"`
	Status         string    `json:"status"`
	Root           string    `json:"root,omitempty"`
	Total          int       `json:"total,omitempty"`
	Seen           int       `json:"seen,omitempty"`
	Indexed        int       `json:"indexed,omitempty"`
	Skipped        int       `json:"skipped,omitempty"`
	Failed         int       `json:"failed,omitempty"`
	AlreadyRunning bool      `json:"already_running,omitempty"`
}

// FolderOption describes a selectable folder inside the mounted library root.
type FolderOption struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	RelativePath string `json:"relative_path"`
	ImageCount   int    `json:"image_count"`
}

type indexedEntry struct {
	id      uuid.UUID
	albumID *uuid.UUID
}

// Scanner indexes a library folder in place through the real reference + auto-tag
// pipeline. It never copies, moves, or modifies library files.
type Scanner struct {
	repo   repository.Repository
	faces  *service.FaceService
	tagSvc *service.PhotoTagService
	cfg    Config

	userID  uuid.UUID
	albumID uuid.UUID
	// indexed caches every photo already indexed for the default scan user so
	// recurring scans don't re-index or re-autotag. Updated as files are indexed.
	indexed map[string]indexedEntry

	mu              sync.Mutex // guards scanning, scanningUsers, jobs, reconciledUsers, revisions, and job progress fields
	scanning        bool
	scanningUsers   map[uuid.UUID]bool
	reconciledUsers map[uuid.UUID]bool
	revisions       map[uuid.UUID]int64
	prepared        bool
	prepareMu       sync.Mutex
	jobs            map[uuid.UUID]*domain.ScanJob
	latestID        uuid.UUID
	bgSem           chan struct{} // bounds concurrent background autotag/metadata goroutines
}

// New wires a scanner to existing services.
func New(
	repo repository.Repository,
	faces *service.FaceService,
	tagSvc *service.PhotoTagService,
	cfg Config,
) *Scanner {
	if cfg.Interval <= 0 {
		cfg.Interval = 60 * time.Second
	}
	if cfg.WatchInterval <= 0 {
		cfg.WatchInterval = 4 * time.Second
	}
	if cfg.WatchDebounce <= 0 {
		cfg.WatchDebounce = 400 * time.Millisecond
	}
	if cfg.Username == "" {
		cfg.Username = "ingest"
	}
	if cfg.Password == "" {
		cfg.Password = "ingest"
	}
	if cfg.Album == "" {
		cfg.Album = "Scans"
	}
	return &Scanner{
		repo:            repo,
		faces:           faces,
		tagSvc:          tagSvc,
		cfg:             cfg,
		indexed:         map[string]indexedEntry{},
		scanningUsers:   map[uuid.UUID]bool{},
		reconciledUsers: map[uuid.UUID]bool{},
		revisions:       map[uuid.UUID]int64{},
		jobs:            map[uuid.UUID]*domain.ScanJob{},
		bgSem:           make(chan struct{}, 4),
	}
}

// RevisionForUser returns a monotonically increasing counter bumped whenever
// new photos are indexed or organized into albums for userID.
func (s *Scanner) RevisionForUser(userID uuid.UUID) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revisions[userID]
}

func (s *Scanner) bumpRevision(userID uuid.UUID) {
	if userID == uuid.Nil {
		return
	}
	s.mu.Lock()
	s.revisions[userID]++
	s.mu.Unlock()
}

// ActiveJob returns a snapshot of the currently active scan job, or nil if idle.
func (s *Scanner) ActiveJob() *domain.ScanJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if job.Active {
			copyJob := *job
			return &copyJob
		}
	}
	return nil
}

// LatestJob returns a snapshot of the currently active scan job, or the most
// recently finished scan job so clients can inspect final totals.
func (s *Scanner) LatestJob() *domain.ScanJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if job.Active {
			copyJob := *job
			return &copyJob
		}
	}
	if s.latestID != uuid.Nil {
		if job, ok := s.jobs[s.latestID]; ok && job != nil {
			copyJob := *job
			return &copyJob
		}
	}
	return nil
}

// LatestJobForUser returns a snapshot of the active scan job, or the most recent
// completed/failed scan job for userID (isolated per user when userID != Nil).
func (s *Scanner) LatestJobForUser(userID uuid.UUID) *domain.ScanJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if job.Active && (userID == uuid.Nil || job.UserID == userID) {
			copyJob := *job
			copyJob.Revision = s.revisions[userID]
			return &copyJob
		}
	}
	if userID != uuid.Nil {
		var best *domain.ScanJob
		for _, job := range s.jobs {
			if job != nil && job.UserID == userID {
				if best == nil || job.StartedAt.After(best.StartedAt) {
					best = job
				}
			}
		}
		if best != nil {
			copyJob := *best
			copyJob.Revision = s.revisions[userID]
			return &copyJob
		}
		return nil
	}
	if s.latestID != uuid.Nil {
		if job, ok := s.jobs[s.latestID]; ok && job != nil {
			copyJob := *job
			copyJob.Revision = s.revisions[userID]
			return &copyJob
		}
	}
	return nil
}

// LibraryRoot returns the configured global library root path.
func (s *Scanner) LibraryRoot() string {
	return s.cfg.LibraryRoot
}

// ResolveUserRoot validates and resolves a user-chosen folder preference.
// When LibraryRoot is configured, relative names or subpaths are resolved strictly
// inside LibraryRoot (with symlink evaluation) to prevent directory traversal;
// arbitrary host directories outside a configured LibraryRoot are rejected.
func (s *Scanner) ResolveUserRoot(folder string) (string, error) {
	trimmed := strings.TrimSpace(folder)
	base := strings.TrimSpace(s.cfg.LibraryRoot)
	if base == "" {
		return "", errors.New("no library folder configured")
	}
	cleanBase := filepath.Clean(base)
	evalBase, err := filepath.EvalSymlinks(cleanBase)
	if err != nil {
		evalBase = cleanBase
	}
	infoBase, err := os.Stat(evalBase)
	if err != nil || !infoBase.IsDir() {
		return "", fmt.Errorf("library root %q is not an accessible directory", cleanBase)
	}
	if trimmed == "" {
		return evalBase, nil
	}

	var candidate string
	normalized := filepath.FromSlash(strings.ReplaceAll(trimmed, "\\", "/"))
	baseSlash := filepath.ToSlash(cleanBase)
	normSlash := strings.ReplaceAll(trimmed, "\\", "/")
	if normSlash == baseSlash || strings.HasPrefix(normSlash, strings.TrimRight(baseSlash, "/")+"/") {
		candidate = filepath.Clean(normalized)
	} else if filepath.IsAbs(normalized) {
		candidate = filepath.Clean(normalized)
	} else {
		rel := strings.TrimLeft(normalized, `/\`)
		candidate = filepath.Clean(filepath.Join(cleanBase, rel))
	}
	evalCand, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("folder %q does not exist or is not a directory", trimmed)
	}
	relCheck, err := filepath.Rel(evalBase, evalCand)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("folder must stay inside mounted library %q", cleanBase)
	}
	info, err := os.Stat(evalCand)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("folder %q does not exist or is not a directory", trimmed)
	}
	return evalCand, nil
}

// ListSubfolders enumerates selectable folders inside LibraryRoot along with
// their image counts so users can pick a subfolder from the UI.
func (s *Scanner) ListSubfolders() ([]FolderOption, error) {
	base := strings.TrimSpace(s.cfg.LibraryRoot)
	if base == "" {
		return []FolderOption{}, nil
	}
	cleanBase := filepath.Clean(base)
	info, err := os.Stat(cleanBase)
	if err != nil || !info.IsDir() {
		return []FolderOption{}, nil
	}

	out := []FolderOption{{
		Name:         "All mounted folders",
		Path:         cleanBase,
		RelativePath: "",
		ImageCount:   countCandidateImages(cleanBase),
	}}

	entries, err := os.ReadDir(cleanBase)
	if err != nil {
		return out, nil
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		subPath := filepath.Join(cleanBase, entry.Name())
		out = append(out, FolderOption{
			Name:         entry.Name(),
			Path:         subPath,
			RelativePath: entry.Name(),
			ImageCount:   countCandidateImages(subPath),
		})
	}
	return out, nil
}

type albumResolver struct {
	repo         repository.Repository
	userID       uuid.UUID
	defaultTitle string
	byKey        map[string]uuid.UUID
	scansAlbumID uuid.UUID
}

func newAlbumResolver(ctx context.Context, repo repository.Repository, userID uuid.UUID, scansTitle string) (*albumResolver, error) {
	albums, err := repo.GetAlbumsByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list albums: %w", err)
	}
	res := &albumResolver{
		repo:         repo,
		userID:       userID,
		defaultTitle: scansTitle,
		byKey:        make(map[string]uuid.UUID, len(albums)),
	}
	for _, a := range albums {
		if a == nil {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(a.Title))
		if key != "" {
			res.byKey[key] = a.ID
		}
		if scansTitle != "" && strings.EqualFold(a.Title, scansTitle) {
			res.scansAlbumID = a.ID
		}
	}
	return res, nil
}

func (r *albumResolver) getOrCreate(ctx context.Context, title string) (uuid.UUID, error) {
	clean := strings.TrimSpace(title)
	if clean == "" {
		clean = r.defaultTitle
	}
	key := strings.ToLower(clean)
	if id, ok := r.byKey[key]; ok && id != uuid.Nil {
		return id, nil
	}
	now := time.Now()
	alb := &domain.Album{
		ID:        uuid.New(),
		UserID:    r.userID,
		Title:     clean,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := r.repo.CreateAlbum(ctx, alb); err != nil {
		return uuid.Nil, fmt.Errorf("create album %q: %w", clean, err)
	}
	r.byKey[key] = alb.ID
	if r.defaultTitle != "" && strings.EqualFold(clean, r.defaultTitle) {
		r.scansAlbumID = alb.ID
	}
	log.Printf("[scanner] created album %q for user %s", clean, r.userID)
	return alb.ID, nil
}

// albumTitleForPath resolves the album title for a photo at abs inside scanRoot.
// Any subfolder containing photos gets its own album named after its relative
// subfolder path; photos sitting directly inside scanRoot fall back to defaultAlbumTitle.
func albumTitleForPath(scanRoot, abs, defaultAlbumTitle string) string {
	cleanRoot := filepath.Clean(scanRoot)
	parentDir := filepath.Clean(filepath.Dir(abs))
	rel, err := filepath.Rel(cleanRoot, parentDir)
	if err == nil && rel != "" && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return defaultAlbumTitle
}

// movePhotosByTitle moves batches of photos into albums keyed by title and deletes
// the legacy catch-all Scans album if all of its photos were moved into subfolders.
func (s *Scanner) movePhotosByTitle(ctx context.Context, userID uuid.UUID, resolver *albumResolver, movesByTitle map[string][]uuid.UUID) (int, error) {
	if len(movesByTitle) == 0 {
		return 0, nil
	}
	moved := 0
	for title, photoIDs := range movesByTitle {
		if len(photoIDs) == 0 {
			continue
		}
		destID, err := resolver.getOrCreate(ctx, title)
		if err != nil {
			return moved, err
		}
		if err := s.repo.MovePhotosToAlbum(ctx, userID, photoIDs, destID); err != nil {
			return moved, err
		}
		moved += len(photoIDs)
	}
	if resolver.scansAlbumID != uuid.Nil && moved > 0 {
		if rem, err := s.repo.GetPhotosByAlbumID(ctx, resolver.scansAlbumID); err == nil && len(rem) == 0 {
			if derr := s.repo.DeleteAlbum(ctx, resolver.scansAlbumID, userID); derr == nil {
				log.Printf("[scanner] removed empty legacy album %q for user %s", s.cfg.Album, userID)
				resolver.scansAlbumID = uuid.Nil
			}
		}
	}
	if moved > 0 {
		s.bumpRevision(userID)
	}
	return moved, nil
}

// NeedsLegacyScansReconcile returns true once per server boot if albums contains
// the catch-all scan album (e.g. "Scans") that may contain unsplit subfolder photos.
func (s *Scanner) NeedsLegacyScansReconcile(albums []*domain.Album) bool {
	if strings.TrimSpace(s.cfg.LibraryRoot) == "" || strings.TrimSpace(s.cfg.Album) == "" {
		return false
	}
	var userID uuid.UUID
	hasScans := false
	for _, a := range albums {
		if a == nil {
			continue
		}
		userID = a.UserID
		if strings.EqualFold(a.Title, s.cfg.Album) {
			hasScans = true
		}
	}
	if !hasScans || userID == uuid.Nil {
		return false
	}
	s.mu.Lock()
	done := s.reconciledUsers[userID]
	s.mu.Unlock()
	return !done
}

// ReconcileScansAlbum moves any already-indexed photos in a user's legacy "Scans"
// album that reside in subfolders of LibraryRoot into per-subfolder albums.
func (s *Scanner) ReconcileScansAlbum(ctx context.Context, userID uuid.UUID) (bool, error) {
	if userID == uuid.Nil || strings.TrimSpace(s.cfg.LibraryRoot) == "" {
		return false, nil
	}
	s.mu.Lock()
	if s.reconciledUsers[userID] {
		s.mu.Unlock()
		return false, nil
	}
	s.reconciledUsers[userID] = true
	s.mu.Unlock()

	resolver, err := newAlbumResolver(ctx, s.repo, userID, s.cfg.Album)
	if err != nil {
		return false, err
	}
	if resolver.scansAlbumID == uuid.Nil {
		return false, nil
	}
	photos, err := s.repo.GetPhotosByAlbumID(ctx, resolver.scansAlbumID)
	if err != nil {
		return false, fmt.Errorf("list scans album photos: %w", err)
	}
	if len(photos) == 0 {
		return false, nil
	}

	cleanRoot := filepath.Clean(s.cfg.LibraryRoot)
	movesByTitle := map[string][]uuid.UUID{}
	for _, p := range photos {
		if p == nil || p.FilePath == "" {
			continue
		}
		cleanPath := filepath.Clean(p.FilePath)
		relRoot, rerr := filepath.Rel(cleanRoot, cleanPath)
		if rerr != nil || strings.HasPrefix(relRoot, "..") {
			continue
		}
		targetTitle := albumTitleForPath(cleanRoot, cleanPath, s.cfg.Album)
		if strings.EqualFold(targetTitle, s.cfg.Album) {
			continue
		}
		movesByTitle[targetTitle] = append(movesByTitle[targetTitle], p.ID)
	}
	if len(movesByTitle) == 0 {
		return false, nil
	}
	moved, err := s.movePhotosByTitle(ctx, userID, resolver, movesByTitle)
	return moved > 0, err
}

// EnsureTargets resolves the ingest user (and any existing scan album), creating the user if missing.
// It is safe to call repeatedly.
func (s *Scanner) EnsureTargets(ctx context.Context) error {
	user, err := s.repo.GetUserByLogin(ctx, s.cfg.Username)
	if err != nil || user == nil {
		user, err = s.repo.GetUserByUsername(ctx, s.cfg.Username)
	}
	if err != nil || user == nil {
		hash, herr := bcrypt.GenerateFromPassword([]byte(s.cfg.Password), bcrypt.DefaultCost)
		if herr != nil {
			return fmt.Errorf("hash ingest password: %w", herr)
		}
		now := time.Now()
		user = &domain.User{
			ID:           uuid.New(),
			Username:     s.cfg.Username,
			Email:        s.cfg.Username + "@local.invalid",
			PasswordHash: string(hash),
			IsActive:     true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if cerr := s.repo.CreateUser(ctx, user); cerr != nil {
			return fmt.Errorf("create ingest user %q: %w", s.cfg.Username, cerr)
		}
		log.Printf("[scanner] created ingest user %q", s.cfg.Username)
	}
	s.userID = user.ID

	if albums, aerr := s.repo.GetAlbumsByUserID(ctx, user.ID); aerr == nil {
		for _, a := range albums {
			if strings.EqualFold(a.Title, s.cfg.Album) {
				s.albumID = a.ID
				break
			}
		}
	}
	return nil
}

// Run performs an initial scan and then rescans every cfg.Interval until ctx is
// cancelled. It exits if the library root is unreachable or the existing index
// can't be loaded (so a failed dedupe can't cause duplicate indexing).
func (s *Scanner) Run(ctx context.Context) {
	if _, err := os.Stat(s.cfg.LibraryRoot); err != nil {
		log.Printf("[scanner] library root %s not accessible: %v — scanner disabled", s.cfg.LibraryRoot, err)
		return
	}
	if err := s.prepare(ctx); err != nil {
		log.Printf("[scanner] resolve scan targets: %v — scanner disabled", err)
		return
	}
	if seen, indexed, err := s.runScan(ctx); err != nil {
		if !errors.Is(err, ErrAlreadyScanning) {
			log.Printf("[scanner] initial scan failed: %v", err)
		}
	} else {
		log.Printf("[scanner] initial scan complete: %d image(s) seen, %d newly indexed", seen, indexed)
	}

	s.runWatchLoop(ctx)
}

// prepare resolves the ingest user/album and loads the existing index once.
func (s *Scanner) prepare(ctx context.Context) error {
	s.prepareMu.Lock()
	defer s.prepareMu.Unlock()
	if s.prepared {
		return nil
	}
	if err := s.EnsureTargets(ctx); err != nil {
		return err
	}
	if err := s.loadIndexed(ctx); err != nil {
		return err
	}
	s.prepared = true
	return nil
}

func (s *Scanner) createJobLocked(jobID, userID uuid.UUID, root string) *domain.ScanJob {
	if userID == uuid.Nil {
		userID = s.userID
	}
	if root == "" {
		root = s.cfg.LibraryRoot
	}
	now := time.Now()
	job := &domain.ScanJob{
		ID:            jobID,
		UserID:        userID,
		Root:          root,
		Active:        true,
		Status:        "running",
		StartedAt:     now,
		UpdatedAt:     now,
		CurrentPath:   root,
		CurrentFolder: root,
	}
	s.jobs[jobID] = job
	s.latestID = jobID
	return job
}

func (s *Scanner) finishJobLocked(job *domain.ScanJob, err error) {
	now := time.Now()
	job.Active = false
	job.FinishedAt = &now
	job.UpdatedAt = now
	if err != nil {
		job.Status = "failed"
		job.LastError = err.Error()
		return
	}
	job.Status = "completed"
}

// runScan executes one scan under the scanning mutex so a manual scan and the
// periodic scan never index the same file concurrently.
func (s *Scanner) runScan(ctx context.Context) (int, int, error) {
	s.mu.Lock()
	if s.scanning {
		s.mu.Unlock()
		return 0, 0, ErrAlreadyScanning
	}
	s.scanning = true
	job := s.createJobLocked(uuid.New(), s.userID, s.cfg.LibraryRoot)
	s.mu.Unlock()

	seen, indexed, err := s.scanOnceForTarget(ctx, job, s.cfg.LibraryRoot, s.userID, s.indexed)

	s.mu.Lock()
	s.scanning = false
	s.finishJobLocked(job, err)
	s.mu.Unlock()
	return seen, indexed, err
}

// ScanNow starts an immediate scan for the configured default ingest account.
func (s *Scanner) ScanNow(ctx context.Context) (ScanResult, error) {
	return s.ScanNowForUserFolder(ctx, uuid.Nil, "")
}

// ScanNowForUser starts an immediate background scan into targetUserID's
// library using their saved library folder preference.
func (s *Scanner) ScanNowForUser(ctx context.Context, targetUserID uuid.UUID) (ScanResult, error) {
	return s.ScanNowForUserFolder(ctx, targetUserID, "")
}

// ScanNowForUserFolder starts an immediate background scan into targetUserID's
// library at overrideFolder (or their saved folder, or the global LibraryRoot).
func (s *Scanner) ScanNowForUserFolder(ctx context.Context, targetUserID uuid.UUID, overrideFolder string) (ScanResult, error) {
	var (
		targetIndexed map[string]indexedEntry
		scanRoot      string
		err           error
	)
	if targetUserID == uuid.Nil {
		if err := s.prepare(ctx); err != nil {
			return ScanResult{Status: "error"}, err
		}
		targetUserID = s.userID
		targetIndexed = s.indexed
		scanRoot, err = s.ResolveUserRoot(overrideFolder)
		if err != nil {
			return ScanResult{Status: "error"}, err
		}
	} else {
		folderPref := strings.TrimSpace(overrideFolder)
		if folderPref == "" {
			if u, uerr := s.repo.GetUserByID(ctx, targetUserID); uerr == nil && u != nil {
				folderPref = u.LibraryFolder
			}
		}
		scanRoot, err = s.ResolveUserRoot(folderPref)
		if err != nil {
			return ScanResult{Status: "error"}, err
		}
		idx, err := s.loadIndexedForTarget(ctx, targetUserID)
		if err != nil {
			return ScanResult{Status: "error"}, err
		}
		targetIndexed = idx
	}

	s.mu.Lock()
	isDefaultTarget := targetUserID == s.userID
	if (isDefaultTarget && s.scanning) || s.scanningUsers[targetUserID] {
		for _, job := range s.jobs {
			if job.Active && job.UserID == targetUserID {
				res := ScanResult{
					JobID:          job.ID,
					Status:         "running",
					Root:           job.Root,
					Total:          job.Total,
					Seen:           job.Seen,
					Indexed:        job.Indexed,
					Skipped:        job.Skipped,
					Failed:         job.Failed,
					AlreadyRunning: true,
				}
				s.mu.Unlock()
				return res, nil
			}
		}
		s.mu.Unlock()
		return ScanResult{Status: "already_running", AlreadyRunning: true}, nil
	}
	if isDefaultTarget {
		s.scanning = true
	}
	s.scanningUsers[targetUserID] = true
	jobID := uuid.New()
	job := s.createJobLocked(jobID, targetUserID, scanRoot)
	s.mu.Unlock()

	go func() {
		seen, indexed, err := s.scanOnceForTarget(context.Background(), job, scanRoot, targetUserID, targetIndexed)
		s.mu.Lock()
		if isDefaultTarget {
			s.scanning = false
		}
		delete(s.scanningUsers, targetUserID)
		s.finishJobLocked(job, err)
		s.mu.Unlock()
		if err != nil {
			log.Printf("[scanner] manual scan failed for user %s (%s): %v", targetUserID, scanRoot, err)
		} else {
			log.Printf("[scanner] manual scan complete for user %s (%s): %d image(s) seen, %d newly indexed", targetUserID, scanRoot, seen, indexed)
		}
	}()
	return ScanResult{JobID: jobID, Status: "started", Root: scanRoot}, nil
}

func (s *Scanner) loadIndexedForTarget(ctx context.Context, userID uuid.UUID) (map[string]indexedEntry, error) {
	out := map[string]indexedEntry{}
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		if s.albumID != uuid.Nil {
			photos, err = s.repo.GetPhotosByAlbumID(ctx, s.albumID)
		}
		if err != nil {
			return nil, fmt.Errorf("load existing index: %w", err)
		}
	}
	for _, p := range photos {
		if p == nil {
			continue
		}
		out[filepath.Clean(p.FilePath)] = indexedEntry{id: p.ID, albumID: p.AlbumID}
	}
	return out, nil
}

// loadIndexed caches the file_path of every photo already indexed for the
// ingest user so recurring scans skip them.
func (s *Scanner) loadIndexed(ctx context.Context) error {
	loaded, err := s.loadIndexedForTarget(ctx, s.userID)
	if err != nil {
		return err
	}
	for k, v := range loaded {
		s.indexed[k] = v
	}
	log.Printf("[scanner] loaded %d already-indexed photo(s) for user %s", len(s.indexed), s.userID)
	return nil
}

func countCandidateImages(root string) int {
	cleanRoot := filepath.Clean(root)
	total := 0
	_ = filepath.WalkDir(cleanRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			if filepath.Clean(path) != cleanRoot && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if imageExts[strings.ToLower(filepath.Ext(path))] {
			total++
		}
		return nil
	})
	return total
}

func (s *Scanner) loadManagedStorageRelPaths(ctx context.Context) (map[string]struct{}, error) {
	cleanLib := strings.TrimSpace(s.cfg.LibraryRoot)
	cleanStor := strings.TrimSpace(s.cfg.StorageRoot)
	if cleanLib == "" || cleanStor == "" || s.repo == nil {
		return nil, nil
	}
	cleanStor = filepath.Clean(cleanStor)
	prefix := cleanStor
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	paths, err := s.repo.ListFilePathsWithPrefix(ctx, prefix)
	if err != nil {
		return nil, fmt.Errorf("list managed storage paths: %w", err)
	}
	out := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		rel, rerr := filepath.Rel(cleanStor, filepath.Clean(p))
		if rerr != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		out[filepath.Clean(rel)] = struct{}{}
	}
	return out, nil
}

func sameUnderlyingFile(abs, storCandidate string) bool {
	if filepath.Clean(abs) == filepath.Clean(storCandidate) {
		return true
	}
	libInfo, lerr := os.Stat(abs)
	storInfo, serr := os.Stat(storCandidate)
	if lerr != nil || serr != nil {
		return false
	}
	return os.SameFile(libInfo, storInfo) ||
		(libInfo.Size() == storInfo.Size() && libInfo.ModTime().Equal(storInfo.ModTime()))
}

func (s *Scanner) isManagedInStorage(ctx context.Context, abs string, managedRel map[string]struct{}) bool {
	if strings.TrimSpace(s.cfg.StorageRoot) == "" || strings.TrimSpace(s.cfg.LibraryRoot) == "" {
		return false
	}
	cleanLib := filepath.Clean(s.cfg.LibraryRoot)
	cleanStor := filepath.Clean(s.cfg.StorageRoot)
	rel, err := filepath.Rel(cleanLib, filepath.Clean(abs))
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	rel = filepath.Clean(rel)
	storCandidate := filepath.Join(cleanStor, rel)

	if _, ok := managedRel[rel]; ok {
		return sameUnderlyingFile(abs, storCandidate)
	}
	if s.cfg.IsStorageInFlight != nil && s.cfg.IsStorageInFlight(storCandidate) {
		return true
	}
	// Live re-check in case an upload committed to the DB while this walk was in progress.
	if s.repo != nil && sameUnderlyingFile(abs, storCandidate) {
		if paths, perr := s.repo.ListFilePathsWithPrefix(ctx, storCandidate); perr == nil {
			for _, lp := range paths {
				if filepath.Clean(lp) == storCandidate {
					if managedRel != nil {
						managedRel[rel] = struct{}{}
					}
					return true
				}
			}
		}
	}
	return false
}

func (s *Scanner) scanOnceForTarget(ctx context.Context, job *domain.ScanJob, scanRoot string, targetUserID uuid.UUID, indexedSet map[string]indexedEntry) (int, int, error) {
	if scanRoot == "" {
		scanRoot = s.cfg.LibraryRoot
	}
	defaultAlbumTitle := s.cfg.Album
	if strings.TrimSpace(s.cfg.LibraryRoot) == "" || filepath.Clean(scanRoot) != filepath.Clean(s.cfg.LibraryRoot) {
		if base := filepath.Base(filepath.Clean(scanRoot)); base != "" && base != "." && base != string(filepath.Separator) {
			defaultAlbumTitle = base
		}
	}

	resolver, err := newAlbumResolver(ctx, s.repo, targetUserID, s.cfg.Album)
	if err != nil {
		return 0, 0, err
	}
	managedRel, err := s.loadManagedStorageRelPaths(ctx)
	if err != nil {
		return 0, 0, err
	}

	total := countCandidateImages(scanRoot)
	s.mu.Lock()
	job.Total = total
	job.UpdatedAt = time.Now()
	s.mu.Unlock()

	seen, indexed, skipped, failed := 0, 0, 0, 0
	pendingMoves := map[string][]uuid.UUID{}
	walkErr := filepath.WalkDir(scanRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if d == nil {
				return err
			}
			log.Printf("[scanner] walk %s: %v", path, err)
			return nil
		}
		if d.IsDir() {
			if filepath.Clean(path) != filepath.Clean(scanRoot) && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !imageExts[strings.ToLower(filepath.Ext(path))] {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		seen++
		abs := filepath.Clean(path)
		folder := filepath.Dir(abs)
		targetTitle := albumTitleForPath(scanRoot, abs, defaultAlbumTitle)
		var lastErr string

		if existing, ok := indexedSet[abs]; ok {
			skipped++
			if existing.albumID == nil || (resolver.scansAlbumID != uuid.Nil && *existing.albumID == resolver.scansAlbumID && !strings.EqualFold(targetTitle, s.cfg.Album)) {
				pendingMoves[targetTitle] = append(pendingMoves[targetTitle], existing.id)
			}
		} else if s.isManagedInStorage(ctx, abs, managedRel) {
			skipped++
		} else if destAlbumID, aerr := resolver.getOrCreate(ctx, targetTitle); aerr != nil {
			log.Printf("[scanner] failed to resolve album %q for %q: %v", targetTitle, abs, aerr)
			failed++
			lastErr = aerr.Error()
		} else if photoID, ierr := s.indexFileFor(ctx, abs, targetUserID, destAlbumID); ierr != nil {
			log.Printf("[scanner] failed to index %q: %v", abs, ierr)
			failed++
			lastErr = ierr.Error()
		} else {
			entry := indexedEntry{id: photoID, albumID: &destAlbumID}
			indexedSet[abs] = entry
			if targetUserID == s.userID && s.indexed != nil {
				s.indexed[abs] = entry
			}
			indexed++
			if indexed%25 == 0 {
				log.Printf("[scanner] progress: %d newly indexed (total seen %d)", indexed, seen)
			}
		}

		s.mu.Lock()
		job.Seen = seen
		job.Indexed = indexed
		job.Skipped = skipped
		job.Failed = failed
		job.CurrentPath = abs
		job.CurrentFolder = folder
		if lastErr != "" {
			job.LastError = lastErr
		}
		job.UpdatedAt = time.Now()
		s.mu.Unlock()
		return nil
	})
	if len(pendingMoves) > 0 && ctx.Err() == nil {
		if _, merr := s.movePhotosByTitle(ctx, targetUserID, resolver, pendingMoves); merr != nil {
			log.Printf("[scanner] failed to reorganize legacy scans into subfolder albums: %v", merr)
		}
	}
	if indexed > 0 {
		s.bumpRevision(targetUserID)
	}
	s.mu.Lock()
	s.reconciledUsers[targetUserID] = true
	s.mu.Unlock()
	if walkErr != nil && ctx.Err() == nil {
		log.Printf("[scanner] scan walk ended with error: %v", walkErr)
		s.mu.Lock()
		job.LastError = walkErr.Error()
		s.mu.Unlock()
	}
	return seen, indexed, walkErr
}

// indexFileFor creates a database reference (no bytes copied) to abs under targetUserID/targetAlbumID.
func (s *Scanner) indexFileFor(ctx context.Context, abs string, targetUserID, targetAlbumID uuid.UUID) (uuid.UUID, error) {
	contentType, isVid, err := sniffMedia(abs)
	if err != nil {
		return uuid.Nil, err
	}

	meta := map[string]interface{}{
		"source":       "library",
		"content_type": contentType,
	}
	if isVid {
		meta["media_type"] = "video"
		if vm, verr := exif.ExtractVideoMetadata(abs); verr == nil && vm != nil {
			if vm.Width > 0 && vm.Height > 0 {
				meta["width"] = vm.Width
				meta["height"] = vm.Height
				meta["aspect_ratio"] = float64(vm.Width) / float64(vm.Height)
			}
			if vm.DurationSeconds > 0 {
				meta["duration"] = vm.DurationSeconds
			}
			if vm.Make != "" {
				meta["make"] = vm.Make
			}
			if vm.Model != "" {
				meta["camera"] = vm.Model
			} else if vm.Make != "" {
				meta["camera"] = vm.Make
			}
			if vm.TakenAt != nil {
				meta["taken_at"] = vm.TakenAt.UTC().Format(time.RFC3339)
			}
			if vm.GPS != nil {
				meta["gps"] = map[string]interface{}{
					"lat": vm.GPS.Lat, "lng": vm.GPS.Lng,
					"alt": vm.GPS.Alt, "accuracy": vm.GPS.Accuracy,
				}
				meta["location"] = map[string]interface{}{"lat": vm.GPS.Lat, "lng": vm.GPS.Lng}
			}
		}
	} else if pm, merr := exif.ExtractMetadata(abs); merr == nil && pm != nil {
		if pm.Width > 0 && pm.Height > 0 {
			meta["width"] = pm.Width
			meta["height"] = pm.Height
			meta["aspect_ratio"] = float64(pm.Width) / float64(pm.Height)
		}
		if pm.Make != "" {
			meta["make"] = pm.Make
		}
		if pm.Model != "" {
			meta["camera"] = pm.Model
		} else if pm.Make != "" {
			meta["camera"] = pm.Make
		}
		if pm.TakenAt != nil {
			meta["taken_at"] = pm.TakenAt.UTC().Format(time.RFC3339)
		}
		if pm.GPS != nil {
			meta["gps"] = map[string]interface{}{
				"lat": pm.GPS.Lat, "lng": pm.GPS.Lng,
				"alt": pm.GPS.Alt, "accuracy": pm.GPS.Accuracy,
			}
			meta["location"] = map[string]interface{}{"lat": pm.GPS.Lat, "lng": pm.GPS.Lng}
		}
	}
	fileHash, _ := storage.HashFile(abs)

	photo := &domain.Photo{
		ID:        uuid.New(),
		UserID:    targetUserID,
		AlbumID:   &targetAlbumID,
		FilePath:  abs,
		FileHash:  fileHash,
		Metadata:  meta,
		Status:    "pending",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := s.repo.CreatePhoto(ctx, photo); err != nil {
		return uuid.Nil, fmt.Errorf("create photo record: %w", err)
	}

	// Trigger Face Autotagging and AI/EXIF metadata extraction (bounded concurrency).
	if s.faces != nil || s.tagSvc != nil {
		photoID := photo.ID
		uid := targetUserID
		go func() {
			if s.bgSem != nil {
				s.bgSem <- struct{}{}
				defer func() { <-s.bgSem }()
			}
			if s.faces != nil {
				if _, err := s.faces.AutotagPhoto(context.Background(), uid, photoID); err != nil {
					log.Printf("[scanner] autotag failed for %s: %v", photoID, err)
				}
			}
			if s.tagSvc != nil {
				if err := s.tagSvc.ProcessMetadata(context.Background(), photoID, false); err != nil {
					log.Printf("[scanner] metadata processing failed for %s: %v", photoID, err)
				}
			}
		}()
	}

	log.Printf("[scanner] indexed + auto-tagged + metadata-processed %q as photo %s", abs, photo.ID)
	return photo.ID, nil
}

// sniffMedia reports the detected content type of an image or video file and whether it is video.
func sniffMedia(abs string) (string, bool, error) {
	f, err := os.Open(abs)
	if err != nil {
		return "", false, err
	}
	defer f.Close()

	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	b := head[:n]
	ext := strings.ToLower(filepath.Ext(abs))

	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		brand := strings.ToLower(string(b[8:12]))
		switch {
		case strings.HasPrefix(brand, "qt") || ext == ".mov":
			return "video/quicktime", true, nil
		case strings.HasPrefix(brand, "3g"):
			return "video/3gpp", true, nil
		default:
			return "video/mp4", true, nil
		}
	}
	if len(b) >= 4 && b[0] == 0x1A && b[1] == 0x45 && b[2] == 0xDF && b[3] == 0xA3 {
		if strings.Contains(strings.ToLower(string(b)), "webm") || ext == ".webm" {
			return "video/webm", true, nil
		}
		return "video/x-matroska", true, nil
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "AVI " {
		return "video/x-msvideo", true, nil
	}
	if len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP" {
		return "image/webp", false, nil
	}

	contentType := http.DetectContentType(b)
	if strings.HasPrefix(contentType, "image/") {
		return contentType, false, nil
	}
	if strings.HasPrefix(contentType, "video/") {
		return contentType, true, nil
	}
	return "", false, fmt.Errorf("not a supported image or video (detected %q)", contentType)
}

