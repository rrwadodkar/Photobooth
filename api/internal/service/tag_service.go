package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"photobooth-api/internal/ai"
	"photobooth-api/internal/domain"
	"photobooth-api/internal/exif"
	"photobooth-api/internal/geocode"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"

	"github.com/google/uuid"
)

// PhotoTagService manages both person tags on photos and AI/EXIF metadata tagging.
type PhotoTagService struct {
	aiClient *ai.Client
	repo     repository.Repository
	fs       *storage.FileSystemManager
}

// TagService aliases PhotoTagService for callers that reference the metadata service by its earlier name.
type TagService = PhotoTagService

func NewPhotoTagService(aiClient *ai.Client, repo repository.Repository, fs ...*storage.FileSystemManager) *PhotoTagService {
	var fileStore *storage.FileSystemManager
	if len(fs) > 0 {
		fileStore = fs[0]
	}
	return &PhotoTagService{
		aiClient: aiClient,
		repo:     repo,
		fs:       fileStore,
	}
}

func (s *PhotoTagService) resolvePath(storedPath string) (string, error) {
	if s.fs != nil {
		return s.fs.Resolve(storedPath)
	}
	return storedPath, nil
}

// ProcessMetadata extracts tags and location from an image and updates the photo record.
func (s *PhotoTagService) ProcessMetadata(ctx context.Context, photoID uuid.UUID, force bool) error {
	photo, err := s.repo.GetPhotoByID(ctx, photoID)
	if err != nil {
		return err
	}
	if photo.Metadata == nil {
		photo.Metadata = map[string]interface{}{}
	}

	// If we aren't forcing and tags already exist, skip AI tagging
	if !force {
		if _, ok := photo.Metadata["tags"]; ok {
			return nil
		}
	}

	// Update status to processing
	photo.Status = "processing"
	photo.UpdatedAt = time.Now()
	if err := s.repo.UpdatePhotoMetadata(ctx, photo); err != nil {
		log.Printf("Error updating status to processing for %s: %v", photoID, err)
		// Continue anyway or return? Let's continue but log the error.
	}

	filePath, err := s.resolvePath(photo.FilePath)
	if err != nil {
		return fmt.Errorf("resolve photo path: %w", err)
	}

	// 1. AI Tag Generation (for videos, analyze the lightweight thumbnail frame — never read raw video bytes into RAM)
	aiImagePath := filePath
	isVid := storage.IsVideoExt(filePath)
	if !isVid && photo.Metadata != nil {
		if mt, _ := photo.Metadata["media_type"].(string); strings.EqualFold(mt, "video") {
			isVid = true
		} else if ct, _ := photo.Metadata["content_type"].(string); strings.HasPrefix(strings.ToLower(ct), "video/") {
			isVid = true
		}
	}
	if isVid {
		photo.Metadata["media_type"] = "video"
		if s.fs != nil {
			if thumb, terr := s.fs.EnsureThumbnail(photo.ID, filePath); terr == nil {
				aiImagePath = thumb
			} else {
				aiImagePath = ""
			}
		} else {
			aiImagePath = ""
		}
	}
	if s.aiClient != nil && aiImagePath != "" {
		tags, desc, err := s.fetchTags(ctx, photo.UserID, aiImagePath)
		if err == nil {
			photo.Metadata["tags"] = tags
			photo.Metadata["description"] = desc
			photo.Status = "completed"
		} else {
			log.Printf("Error fetching tags for %s: %v", filePath, err)
			photo.Status = "failed"
		}
	} else if isVid {
		photo.Status = "completed"
	}

	// 2. EXIF / Video Metadata + Dimensions Extraction
	if isVid {
		if vm, verr := exif.ExtractVideoMetadata(filePath); verr == nil && vm != nil {
			applyPhotoMeta(photo.Metadata, &vm.PhotoMeta)
			if vm.DurationSeconds > 0 {
				photo.Metadata["duration"] = vm.DurationSeconds
			}
			if vm.GPS != nil {
				if address, gerr := geocode.ReverseGeocode(ctx, vm.GPS.Lat, vm.GPS.Lng); gerr == nil {
					if meta, ok := photo.Metadata["location"].(map[string]interface{}); ok {
						meta["address"] = address
					}
				}
			}
		}
	} else if pm, err := exif.ExtractMetadata(filePath); err == nil && pm != nil {
		applyPhotoMeta(photo.Metadata, pm)
		if pm.GPS != nil {
			address, err := geocode.ReverseGeocode(ctx, pm.GPS.Lat, pm.GPS.Lng)
			if err == nil {
				if meta, ok := photo.Metadata["location"].(map[string]interface{}); ok {
					meta["address"] = address
				}
			}
		}
	} else {
		log.Printf("Error extracting EXIF metadata for %s: %v", filePath, err)
	}

	// Best-effort thumbnail caching
	if s.fs != nil {
		if _, err := s.fs.EnsureThumbnail(photo.ID, filePath); err != nil {
			log.Printf("Thumbnail generation skipped for %s: %v", photo.ID, err)
		}
	}

	// Merge newly extracted AI + EXIF fields onto the latest DB row so concurrent
	// user edits (e.g. title/place patched while AI was running) are preserved.
	target := photo
	if latest, err := s.repo.GetPhotoByID(ctx, photoID); err == nil && latest != nil {
		merged := map[string]interface{}{}
		for k, v := range photo.Metadata {
			merged[k] = v
		}
		for k, v := range latest.Metadata {
			if _, hasAI := photo.Metadata[k]; !hasAI || force {
				merged[k] = v
			} else if k == "title" || k == "place" || k == "location_name" {
				merged[k] = v
			}
		}
		latest.Metadata = merged
		latest.Status = photo.Status
		target = latest
	}
	target.UpdatedAt = time.Now()
	return s.repo.UpdatePhotoMetadata(ctx, target)
}

// BackfillMetadata retries metadata/AI processing for all pending or failed photos owned by userID.
func (s *PhotoTagService) BackfillMetadata(ctx context.Context, userID uuid.UUID) (int, error) {
	photos, err := s.repo.ListPhotosNeedingMetadata(ctx, userID)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, p := range photos {
		if err := s.ProcessMetadata(ctx, p.ID, true); err == nil {
			processed++
		}
	}
	return processed, nil
}

// SyncExifMetadata re-extracts EXIF metadata (camera, make, dimensions, taken_at,
// valid non-zero GPS coordinates) and reverse-geocodes missing addresses across
// all active photos owned by userID without wiping user-supplied tags/places.
func (s *PhotoTagService) SyncExifMetadata(ctx context.Context, userID uuid.UUID) (int, error) {
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, p := range photos {
		if ctx.Err() != nil {
			break
		}
		if p.DeletedAt != nil {
			continue
		}
		if p.Metadata == nil {
			p.Metadata = map[string]interface{}{}
		}
		changed := false
		if pm, err := exif.ExtractMetadata(p.FilePath); err == nil && pm != nil {
			beforeJSON, _ := json.Marshal(p.Metadata)
			applyPhotoMeta(p.Metadata, pm)
			afterJSON, _ := json.Marshal(p.Metadata)
			if !bytes.Equal(beforeJSON, afterJSON) {
				changed = true
			}
		}
		// Reverse-geocode valid non-zero coordinates if address is not yet populated.
		if loc, ok := p.Metadata["location"].(map[string]interface{}); ok {
			addr, _ := loc["address"].(string)
			lat, okLat := toFloat64(loc["lat"])
			lng, okLng := toFloat64(loc["lng"])
			if strings.TrimSpace(addr) == "" && okLat && okLng && (lat != 0 || lng != 0) {
				geoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				resolved, geoErr := geocode.ReverseGeocode(geoCtx, lat, lng)
				cancel()
				if geoErr == nil && strings.TrimSpace(resolved) != "" {
					loc["address"] = resolved
					p.Metadata["location"] = loc
					changed = true
				}
			}
		}
		if changed {
			p.UpdatedAt = time.Now()
			if err := s.repo.UpdatePhotoMetadata(ctx, p); err == nil {
				updated++
			}
		}
	}
	return updated, nil
}

// TagPhoto adds a person to a photo, optionally with a normalized bounding box.
// box may be nil for a whole-photo tag.
func (s *PhotoTagService) TagPhoto(ctx context.Context, userID, photoID, personID uuid.UUID, box *[4]float64) (*domain.PhotoTag, error) {
	photo, err := s.repo.GetPhotoByID(ctx, photoID)
	if err != nil {
		return nil, err
	}
	if photo.UserID != userID {
		return nil, errors.New("photo not found")
	}
	if _, err := s.repo.GetPerson(ctx, personID, userID); err != nil {
		return nil, err
	}

	tag := &domain.PhotoTag{
		ID:        uuid.New(),
		PersonID:  personID,
		UserID:    userID,
		PhotoID:   photoID,
		CreatedAt: time.Now(),
	}
	if box != nil {
		tag.X = &box[0]
		tag.Y = &box[1]
		tag.W = &box[2]
		tag.H = &box[3]
	}
	if err := s.repo.CreatePhotoTag(ctx, tag); err != nil {
		return nil, fmt.Errorf("create photo tag: %w", err)
	}
	tags, err := s.repo.ListTagsByPhoto(ctx, photoID)
	if err != nil {
		return tag, nil
	}
	for _, t := range tags {
		if t.ID == tag.ID {
			return t, nil
		}
	}
	return tag, nil
}

// ListTagsForPhoto returns all people tagged on a photo.
func (s *PhotoTagService) ListTagsForPhoto(ctx context.Context, photoID uuid.UUID) ([]*domain.PhotoTag, error) {
	return s.repo.ListTagsByPhoto(ctx, photoID)
}

// DeleteTag removes a tag owned by the given user.
func (s *PhotoTagService) DeleteTag(ctx context.Context, id, userID uuid.UUID) error {
	return s.repo.DeletePhotoTag(ctx, id, userID)
}

// PhotosByPerson returns all photos a person is tagged in, across all albums.
func (s *PhotoTagService) PhotosByPerson(ctx context.Context, personID, userID uuid.UUID) ([]*domain.Photo, error) {
	return s.repo.ListPhotosByPerson(ctx, personID, userID)
}

func (s *PhotoTagService) fetchTags(ctx context.Context, userID uuid.UUID, filePath string) ([]string, string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()

	bytes, err := io.ReadAll(file)
	if err != nil {
		return nil, "", err
	}

	b64 := base64.StdEncoding.EncodeToString(bytes)
	waitTimeout := 120 * time.Second
	var opts []ai.EnqueueOption
	if settings, err := s.repo.GetAISettings(ctx, userID); err == nil && settings != nil {
		if settings.TimeoutSeconds > 120 {
			waitTimeout = time.Duration(settings.TimeoutSeconds) * time.Second
		}
		opts = append(opts, ai.WithConfig(&ai.InferenceConfig{
			Provider:          settings.Provider,
			BaseURL:           settings.BaseURL,
			Model:             settings.Model,
			APIKey:            settings.APIKey,
			FallbackProviders: settings.FallbackProviders,
			TimeoutSeconds:    settings.TimeoutSeconds,
			MaxTokens:         settings.MaxTokens,
		}))
	}
	res, err := s.aiClient.RunWithOptions(ctx, "scene", b64, waitTimeout, opts...)

	if err != nil {
		return nil, "", err
	}

	var sceneData struct {
		Description string   `json:"description"`
		Tags        []string `json:"tags"`
	}
	if err := json.Unmarshal(res.Scene, &sceneData); err != nil {
		// Fallback if JSON is malformed
		return nil, "Error parsing scene tags", nil
	}

	tags := CanonicalizeAITags(sceneData.Tags)
	if len(tags) == 0 && strings.TrimSpace(sceneData.Description) != "" {
		tags = ExtractTagsFromDescription(sceneData.Description)
	}
	return tags, sceneData.Description, nil
}

// ConsolidateLibraryTags normalizes and clubs existing AI-generated photo tags
// into canonical key tags across the database, and recovers tags from AI
// descriptions when structured tags were omitted. Returns updated photo count.
func (s *PhotoTagService) ConsolidateLibraryTags(ctx context.Context) (int, error) {
	if s.repo == nil {
		return 0, nil
	}
	photos, err := s.repo.ListPhotosWithAITags(ctx)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, ph := range photos {
		if ctx.Err() != nil {
			break
		}
		if ph == nil || ph.Metadata == nil {
			continue
		}
		rawList := photoTagsSlice(ph.Metadata["tags"])
		canon := CanonicalizeAITags(rawList)
		if len(canon) == 0 {
			if desc, ok := ph.Metadata["description"].(string); ok && strings.TrimSpace(desc) != "" {
				canon = ExtractTagsFromDescription(desc)
			}
		}
		if len(canon) == 0 || stringSlicesEqual(rawList, canon) {
			continue
		}
		if uerr := s.repo.UpdatePhotoTags(ctx, ph.ID, canon); uerr == nil {
			updated++
		}
	}
	return updated, nil
}

func photoTagsSlice(val interface{}) []string {
	switch v := val.(type) {
	case []string:
		return v
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *PhotoTagService) extractLocation(filePath string) (lat, lng, alt, accuracy float64, err error) {
	// Implementation for EXIF extraction...
	// This will be moved to a helper in the next step.
	return 0, 0, 0, 0, nil
}
