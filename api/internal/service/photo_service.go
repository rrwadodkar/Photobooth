package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/exif"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"
)

// ErrDuplicatePhoto is returned when an upload's SHA-256 matches an existing active photo.
var ErrDuplicatePhoto = errors.New("duplicate photo already exists")

// ErrUnsupportedImageType is returned when an uploaded payload does not match an allowlisted raster image signature.
var ErrUnsupportedImageType = errors.New("unsupported image format: only JPEG, PNG, WebP, and GIF images are allowed")

var allowedRasterImageMIMEs = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
	"image/gif":  true,
}

// sniffSafeImageContentType reads up to 512 bytes to verify the binary signature
// belongs to a safe raster image format and returns a reassembled reader.
func sniffSafeImageContentType(r io.Reader) (string, io.Reader, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", nil, err
	}
	head = head[:n]
	if len(head) == 0 {
		return "", nil, ErrUnsupportedImageType
	}
	detected := http.DetectContentType(head)
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		detected = "image/webp"
	}
	if !allowedRasterImageMIMEs[detected] {
		return "", nil, ErrUnsupportedImageType
	}
	return detected, io.MultiReader(bytes.NewReader(head), r), nil
}

// PhotoService handles photo upload, lifecycle (favorites, trash), search, and batch actions.
type PhotoService struct {
	repo       repository.Repository
	fs         *storage.FileSystemManager
	tagService *PhotoTagService
}

// NewPhotoService wires a repository, filesystem manager, and tag service.
func NewPhotoService(repo repository.Repository, fs *storage.FileSystemManager, tagSvc *PhotoTagService) *PhotoService {
	return &PhotoService{repo: repo, fs: fs, tagService: tagSvc}
}

// UploadPhoto saves the image bytes to disk, deduplicates by SHA-256, extracts
// initial dimensions/EXIF, and persists the metadata row.
func (s *PhotoService) UploadPhoto(ctx context.Context, userID, albumID uuid.UUID, content io.Reader, contentType string) (*domain.Photo, error) {
	safeType, safeReader, err := sniffSafeImageContentType(content)
	if err != nil {
		return nil, err
	}

	photoID := uuid.New()
	now := time.Now()

	filePath, fileHash, err := s.fs.SavePhotoWithHash(userID, albumID, photoID, safeReader)
	if err != nil {
		return nil, err
	}

	if existing, err := s.repo.FindPhotoByHash(ctx, userID, fileHash); err == nil && existing != nil {
		_ = s.fs.DeletePhoto(filePath)
		return existing, ErrDuplicatePhoto
	}

	meta := map[string]interface{}{"content_type": safeType}
	if pm, err := exif.ExtractMetadata(filePath); err == nil && pm != nil {
		applyPhotoMeta(meta, pm)
	}
	// Best-effort eager thumbnail so the grid renders immediately.
	if _, err := s.fs.EnsureThumbnail(photoID, filePath); err != nil {
		log.Printf("thumbnail generation skipped for %s: %v", photoID, err)
	}

	photo := &domain.Photo{
		ID:        photoID,
		UserID:    userID,
		AlbumID:   &albumID,
		FilePath:  filePath,
		FileHash:  fileHash,
		Metadata:  meta,
		Status:    "pending",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.CreatePhoto(ctx, photo); err != nil {
		_ = s.fs.DeletePhoto(filePath)
		s.fs.DeleteThumbnail(photoID)
		return nil, err
	}
	if s.tagService != nil {
		go func() {
			if err := s.tagService.ProcessMetadata(context.Background(), photoID, false); err != nil {
				log.Printf("metadata processing failed for photo %s: %v", photoID, err)
			}
		}()
	}
	return photo, nil
}

func applyPhotoMeta(meta map[string]interface{}, pm *exif.PhotoMeta) {
	if pm.Orientation >= 2 && pm.Orientation <= 8 {
		meta["orientation"] = pm.Orientation
	}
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
			"lat":      pm.GPS.Lat,
			"lng":      pm.GPS.Lng,
			"alt":      pm.GPS.Alt,
			"accuracy": pm.GPS.Accuracy,
		}
		meta["location"] = map[string]interface{}{
			"lat": pm.GPS.Lat,
			"lng": pm.GPS.Lng,
		}
	}
}

// GetPhotosByAlbumID returns all active photos in an album.
func (s *PhotoService) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	return s.repo.GetPhotosByAlbumID(ctx, albumID)
}

// GetPhotoByID returns a single photo by ID.
func (s *PhotoService) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	return s.repo.GetPhotoByID(ctx, id)
}

// DeletePhoto soft-deletes an active photo (moves to trash), or permanently
// removes it when already trashed or when permanent=true.
func (s *PhotoService) DeletePhoto(ctx context.Context, id, userID uuid.UUID, permanent ...bool) error {
	photo, err := s.repo.GetPhotoByID(ctx, id)
	if err != nil {
		return err
	}
	if photo.UserID != userID {
		return errors.New("unauthorized access")
	}
	forcePerm := len(permanent) > 0 && permanent[0]
	if !forcePerm && photo.DeletedAt == nil {
		return s.repo.SoftDeletePhoto(ctx, id, userID)
	}
	if err := s.repo.DeletePhoto(ctx, id, userID); err != nil {
		return err
	}
	if s.fs != nil {
		s.fs.DeleteThumbnail(id)
		if s.fs.IsLibraryPath(photo.FilePath) {
			log.Printf("photo %q is a read-only library reference; DB row removed, source left untouched", id)
			return nil
		}
		if err := s.fs.DeletePhoto(photo.FilePath); err != nil {
			log.Printf("photo %q deleted from DB but file %q could not be removed: %v", id, photo.FilePath, err)
		}
	}
	return nil
}

// RestorePhoto restores a soft-deleted photo from trash.
func (s *PhotoService) RestorePhoto(ctx context.Context, id, userID uuid.UUID) error {
	return s.repo.RestorePhoto(ctx, id, userID)
}

// ListTrashedPhotos lists the user's soft-deleted photos enriched with serving URLs.
func (s *PhotoService) ListTrashedPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	photos, err := s.repo.ListTrashedPhotos(ctx, userID)
	if err != nil {
		return nil, err
	}
	return normalizePhotos(photos), nil
}

// EmptyTrash permanently deletes all soft-deleted photos owned by userID.
func (s *PhotoService) EmptyTrash(ctx context.Context, userID uuid.UUID) (int, error) {
	trashed, err := s.repo.ListTrashedPhotos(ctx, userID)
	if err != nil {
		return 0, err
	}
	deleted := 0
	for _, p := range trashed {
		if err := s.DeletePhoto(ctx, p.ID, userID, true); err == nil {
			deleted++
		}
	}
	return deleted, nil
}

// PurgeExpiredTrash permanently removes trashed photos older than maxAge.
func (s *PhotoService) PurgeExpiredTrash(ctx context.Context, maxAge time.Duration) (int, error) {
	purged, err := s.repo.DeleteExpiredTrashedPhotos(ctx, time.Now().Add(-maxAge))
	if err != nil {
		return 0, err
	}
	for _, p := range purged {
		if s.fs != nil {
			s.fs.DeleteThumbnail(p.ID)
			if !s.fs.IsLibraryPath(p.FilePath) {
				_ = s.fs.DeletePhoto(p.FilePath)
			}
		}
	}
	return len(purged), nil
}

// EditPhotoMetadata updates user-editable metadata fields (title, description, tags, place, taken_at).
func (s *PhotoService) EditPhotoMetadata(ctx context.Context, id, userID uuid.UUID, updates map[string]interface{}) (*domain.Photo, error) {
	photo, err := s.repo.GetPhotoByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if photo.UserID != userID || photo.DeletedAt != nil {
		return nil, errors.New("photo not found")
	}
	if photo.Metadata == nil {
		photo.Metadata = map[string]interface{}{}
	}
	for _, key := range []string{"title", "description", "tags", "place", "taken_at"} {
		if val, ok := updates[key]; ok {
			photo.Metadata[key] = val
		}
	}
	photo.UpdatedAt = time.Now()
	if err := s.repo.UpdatePhotoMetadata(ctx, photo); err != nil {
		return nil, err
	}
	normalizePhotos([]*domain.Photo{photo})
	return photo, nil
}

// ToggleFavorite flips is_favorite on an active photo and returns the new value.
func (s *PhotoService) ToggleFavorite(ctx context.Context, id, userID uuid.UUID) (bool, error) {
	photo, err := s.repo.GetPhotoByID(ctx, id)
	if err != nil {
		return false, err
	}
	if photo.UserID != userID || photo.DeletedAt != nil {
		return false, errors.New("photo not found")
	}
	next := !photo.IsFavorite
	if err := s.repo.SetPhotoFavorite(ctx, id, userID, next); err != nil {
		return false, err
	}
	return next, nil
}

// BatchAction performs a bulk operation ("move", "delete", "permanent_delete",
// "restore", "favorite", "unfavorite") across photoIDs owned by userID.
func (s *PhotoService) BatchAction(ctx context.Context, userID uuid.UUID, action string, photoIDs []uuid.UUID, albumID *uuid.UUID) (int, error) {
	if len(photoIDs) == 0 {
		return 0, nil
	}
	switch strings.ToLower(action) {
	case "move":
		if albumID == nil || *albumID == uuid.Nil {
			return 0, errors.New("album_id is required for move")
		}
		alb, err := s.repo.GetAlbumByID(ctx, *albumID)
		if err != nil || alb.UserID != userID {
			return 0, errors.New("target album not found")
		}
		if err := s.repo.MovePhotosToAlbum(ctx, userID, photoIDs, *albumID); err != nil {
			return 0, err
		}
		return len(photoIDs), nil
	case "delete", "permanent_delete", "restore", "favorite", "unfavorite":
		affected := 0
		for _, pid := range photoIDs {
			var err error
			switch strings.ToLower(action) {
			case "delete":
				err = s.DeletePhoto(ctx, pid, userID, false)
			case "permanent_delete":
				err = s.DeletePhoto(ctx, pid, userID, true)
			case "restore":
				err = s.RestorePhoto(ctx, pid, userID)
			case "favorite":
				err = s.repo.SetPhotoFavorite(ctx, pid, userID, true)
			case "unfavorite":
				err = s.repo.SetPhotoFavorite(ctx, pid, userID, false)
			}
			if err == nil {
				affected++
			}
		}
		return affected, nil
	default:
		return 0, errors.New("unsupported batch action")
	}
}

// SearchPhotos queries active user photos using server-side filters and enriches serving URLs.
func (s *PhotoService) SearchPhotos(ctx context.Context, userID uuid.UUID, filter domain.PhotoSearchFilter) ([]*domain.Photo, error) {
	photos, err := s.repo.SearchPhotos(ctx, userID, filter)
	if err != nil {
		return nil, err
	}
	return normalizePhotos(photos), nil
}

// photoServingURL returns the URL that serves a photo's bytes.
func photoServingURL(photoID uuid.UUID) string {
	return "/api/v1/photos/" + photoID.String()
}

// normalizePhotos guarantees every photo has non-nil Metadata and attaches its
// serving URL at Metadata["url"].
func normalizePhotos(photos []*domain.Photo) []*domain.Photo {
	if photos == nil {
		photos = make([]*domain.Photo, 0)
	}
	for _, p := range photos {
		if p == nil {
			continue
		}
		if p.Metadata == nil {
			p.Metadata = map[string]interface{}{}
		}
		p.Metadata["url"] = photoServingURL(p.ID)
	}
	return photos
}

// ListPhotosByUserID returns all of the user's active photos across every album.
func (s *PhotoService) ListPhotosByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	return normalizePhotos(photos), nil
}

// SaveEditedPhoto persists edited image bytes either by overwriting the active photo
// (mode == "overwrite") or creating a new edited copy (mode == "copy").
func (s *PhotoService) SaveEditedPhoto(ctx context.Context, userID, photoID uuid.UUID, mode, title, contentType string, content io.Reader) (*domain.Photo, error) {
	src, err := s.repo.GetPhotoByID(ctx, photoID)
	if err != nil || src == nil || src.UserID != userID || src.DeletedAt != nil {
		return nil, errors.New("photo not found")
	}
	safeType, safeReader, err := sniffSafeImageContentType(content)
	if err != nil {
		return nil, err
	}

	albID := uuid.Nil
	if src.AlbumID != nil {
		albID = *src.AlbumID
	}

	cloneMeta := func(source map[string]interface{}) map[string]interface{} {
		out := make(map[string]interface{}, len(source)+4)
		for k, v := range source {
			out[k] = v
		}
		delete(out, "url")
		return out
	}

	now := time.Now()
	cleanMode := strings.ToLower(strings.TrimSpace(mode))
	if cleanMode == "overwrite" {
		filePath, fileHash, err := s.fs.SavePhotoWithHash(userID, albID, src.ID, safeReader)
		if err != nil {
			return nil, err
		}
		meta := cloneMeta(src.Metadata)
		meta["content_type"] = safeType
		if pm, err := exif.ExtractMetadata(filePath); err == nil && pm != nil {
			if pm.Width > 0 && pm.Height > 0 {
				meta["width"] = pm.Width
				meta["height"] = pm.Height
				meta["aspect_ratio"] = float64(pm.Width) / float64(pm.Height)
			}
			delete(meta, "orientation")
		}
		if t := strings.TrimSpace(title); t != "" {
			meta["title"] = t
		}
		meta["edited_at"] = now.UTC().Format(time.RFC3339)

		if err := s.repo.UpdatePhotoFile(ctx, src.ID, userID, filePath, fileHash, meta, now); err != nil {
			return nil, err
		}
		s.fs.DeleteThumbnail(src.ID)
		if _, err := s.fs.EnsureThumbnail(src.ID, filePath); err != nil {
			log.Printf("thumbnail refresh skipped for %s: %v", src.ID, err)
		}
		updated := &domain.Photo{
			ID:         src.ID,
			UserID:     src.UserID,
			AlbumID:    src.AlbumID,
			FilePath:   filePath,
			FileHash:   fileHash,
			Metadata:   meta,
			Status:     src.Status,
			IsFavorite: src.IsFavorite,
			CreatedAt:  src.CreatedAt,
			UpdatedAt:  now,
		}
		return normalizePhotos([]*domain.Photo{updated})[0], nil
	}

	// Default mode: "copy" — create a new edited photo in the same album.
	newID := uuid.New()
	filePath, fileHash, err := s.fs.SavePhotoWithHash(userID, albID, newID, safeReader)
	if err != nil {
		return nil, err
	}
	meta := cloneMeta(src.Metadata)
	meta["content_type"] = safeType
	if pm, err := exif.ExtractMetadata(filePath); err == nil && pm != nil {
		if pm.Width > 0 && pm.Height > 0 {
			meta["width"] = pm.Width
			meta["height"] = pm.Height
			meta["aspect_ratio"] = float64(pm.Width) / float64(pm.Height)
		}
		delete(meta, "orientation")
	}
	if t := strings.TrimSpace(title); t != "" {
		meta["title"] = t
	} else if orig, ok := meta["title"].(string); ok && strings.TrimSpace(orig) != "" {
		meta["title"] = strings.TrimSpace(orig) + " (Edited)"
	} else {
		meta["title"] = "Edited photo"
	}
	meta["edited_from"] = src.ID.String()
	meta["edited_at"] = now.UTC().Format(time.RFC3339)

	if _, err := s.fs.EnsureThumbnail(newID, filePath); err != nil {
		log.Printf("thumbnail creation skipped for %s: %v", newID, err)
	}
	created := &domain.Photo{
		ID:        newID,
		UserID:    userID,
		AlbumID:   src.AlbumID,
		FilePath:  filePath,
		FileHash:  fileHash,
		Metadata:  meta,
		Status:    "completed",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.CreatePhoto(ctx, created); err != nil {
		_ = s.fs.DeletePhoto(filePath)
		s.fs.DeleteThumbnail(newID)
		return nil, err
	}
	return normalizePhotos([]*domain.Photo{created})[0], nil
}
