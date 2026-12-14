package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/exif"
	"photobooth-api/internal/geocode"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"
)

// ErrDuplicatePhoto is returned when an upload's SHA-256 matches an existing active photo.
var ErrDuplicatePhoto = errors.New("duplicate photo already exists")

// ErrUnsupportedImageType is returned when an uploaded payload does not match an allowlisted image or video signature.
var ErrUnsupportedImageType = errors.New("unsupported media format: only JPEG, PNG, WebP, GIF images and MP4, MOV, WebM, MKV, 3GP, AVI videos are allowed")

// ErrChunkOffsetMismatch is returned when an upload chunk arrives out of sequence.
var ErrChunkOffsetMismatch = errors.New("chunk offset mismatch")

// ErrUploadSessionNotFound is returned when a chunked upload session does not exist.
var ErrUploadSessionNotFound = errors.New("upload session not found")

var allowedRasterImageMIMEs = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
	"image/gif":  true,
}

var allowedVideoMIMEs = map[string]bool{
	"video/mp4":        true,
	"video/quicktime":  true,
	"video/webm":       true,
	"video/x-matroska": true,
	"video/3gpp":       true,
	"video/x-msvideo":  true,
}

// IsVideoMIME reports whether ct is a supported video MIME type.
func IsVideoMIME(ct string) bool {
	return allowedVideoMIMEs[strings.ToLower(strings.TrimSpace(ct))]
}

// sniffSafeImageContentType validates image headers only (used by image-only flows like Photo Editor).
func sniffSafeImageContentType(r io.Reader) (string, io.Reader, error) {
	detected, reassembled, err := sniffSafeMediaContentType(r, "")
	if err != nil {
		return "", nil, err
	}
	if !allowedRasterImageMIMEs[detected] {
		return "", nil, ErrUnsupportedImageType
	}
	return detected, reassembled, nil
}

// sniffSafeMediaContentType reads up to 512 bytes to verify the binary signature
// belongs to a safe raster image or video format and returns a reassembled reader.
func sniffSafeMediaContentType(r io.Reader, origFilename string) (string, io.Reader, error) {
	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", nil, err
	}
	head = head[:n]
	if len(head) == 0 {
		return "", nil, ErrUnsupportedImageType
	}
	detected := detectSafeMediaMIME(head, origFilename)
	if !allowedRasterImageMIMEs[detected] && !allowedVideoMIMEs[detected] {
		return "", nil, ErrUnsupportedImageType
	}
	return detected, io.MultiReader(bytes.NewReader(head), r), nil
}

func detectSafeMediaMIME(head []byte, origFilename string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(origFilename)))
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return "image/webp"
	}
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "AVI " {
		return "video/x-msvideo"
	}
	// ISO Base Media File Format: [size(4)][ftyp(4)][major_brand(4)]
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		brand := strings.ToLower(string(head[8:12]))
		switch {
		case strings.HasPrefix(brand, "qt") || ext == ".mov":
			return "video/quicktime"
		case strings.HasPrefix(brand, "3g"):
			return "video/3gpp"
		default:
			return "video/mp4"
		}
	}
	// EBML header (WebM / Matroska MKV)
	if len(head) >= 4 && head[0] == 0x1A && head[1] == 0x45 && head[2] == 0xDF && head[3] == 0xA3 {
		lower := strings.ToLower(string(head))
		if strings.Contains(lower, "webm") || ext == ".webm" {
			return "video/webm"
		}
		return "video/x-matroska"
	}
	detected := strings.ToLower(strings.TrimSpace(strings.Split(http.DetectContentType(head), ";")[0]))
	if allowedRasterImageMIMEs[detected] || allowedVideoMIMEs[detected] {
		return detected
	}
	return detected
}

type hashLockEntry struct {
	mu   sync.Mutex
	refs int
}

// PhotoService handles photo upload, lifecycle (favorites, trash), search, and batch actions.
type PhotoService struct {
	repo         repository.Repository
	fs           *storage.FileSystemManager
	tagService   *PhotoTagService
	hashLocksMu  sync.Mutex
	hashLocks    map[string]*hashLockEntry
}

// NewPhotoService wires a repository, filesystem manager, and tag service.
func NewPhotoService(repo repository.Repository, fs *storage.FileSystemManager, tagSvc *PhotoTagService) *PhotoService {
	return &PhotoService{repo: repo, fs: fs, tagService: tagSvc}
}

// lockUploadHash serializes concurrent uploads of the exact same (user, sha256)
// so two simultaneous mobile sync requests cannot bypass FindPhotoByHash.
func (s *PhotoService) lockUploadHash(key string) func() {
	s.hashLocksMu.Lock()
	if s.hashLocks == nil {
		s.hashLocks = make(map[string]*hashLockEntry)
	}
	entry, ok := s.hashLocks[key]
	if !ok {
		entry = &hashLockEntry{}
		s.hashLocks[key] = entry
	}
	entry.refs++
	s.hashLocksMu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		s.hashLocksMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(s.hashLocks, key)
		}
		s.hashLocksMu.Unlock()
	}
}

func extFromMIME(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "video/mp4":
		return ".mp4"
	case "video/quicktime":
		return ".mov"
	case "video/webm":
		return ".webm"
	case "video/x-matroska":
		return ".mkv"
	case "video/3gpp":
		return ".3gp"
	case "video/x-msvideo":
		return ".avi"
	default:
		return ".jpg"
	}
}

func (s *PhotoService) albumFolderName(ctx context.Context, albumID uuid.UUID) string {
	if s.repo == nil || albumID == uuid.Nil {
		return "Uploads"
	}
	alb, err := s.repo.GetAlbumByID(ctx, albumID)
	if err != nil || alb == nil || strings.TrimSpace(alb.Title) == "" {
		return "Uploads"
	}
	return alb.Title
}

// UploadPhoto saves the media bytes (image or video) to disk, deduplicates by SHA-256,
// extracts initial dimensions/EXIF/video metadata, and persists the database row.
func (s *PhotoService) UploadPhoto(ctx context.Context, userID, albumID uuid.UUID, content io.Reader, contentType string, origFilename ...string) (*domain.Photo, error) {
	origName := ""
	if len(origFilename) > 0 {
		origName = origFilename[0]
	}
	safeType, safeReader, err := sniffSafeMediaContentType(content, origName)
	if err != nil {
		return nil, err
	}

	photoID := uuid.New()
	now := time.Now()
	isVid := IsVideoMIME(safeType)

	albumTitle := s.albumFolderName(ctx, albumID)
	filePath, fileHash, releaseFile, err := s.fs.SaveNamedPhotoWithHashTracked(albumTitle, origName, extFromMIME(safeType), photoID, safeReader)
	if err != nil {
		return nil, err
	}
	defer releaseFile()

	unlockHash := s.lockUploadHash(userID.String() + ":" + fileHash)
	if existing, err := s.repo.FindPhotoByHash(ctx, userID, fileHash); err == nil && existing != nil {
		unlockHash()
		_ = s.fs.DeletePhoto(filePath)
		return existing, ErrDuplicatePhoto
	}

	meta := map[string]interface{}{"content_type": safeType}
	if isVid {
		meta["media_type"] = "video"
		if vm, verr := exif.ExtractVideoMetadata(filePath); verr == nil && vm != nil {
			applyPhotoMeta(meta, &vm.PhotoMeta)
			if vm.DurationSeconds > 0 {
				meta["duration"] = vm.DurationSeconds
			}
		}
	} else if pm, err := exif.ExtractMetadata(filePath); err == nil && pm != nil {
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
	err = s.repo.CreatePhoto(ctx, photo)
	unlockHash()
	if err != nil {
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

// CreateUploadSession initializes a resumable chunked upload (typically for large videos).
// When expectedSHA256 is supplied and matches an existing active photo, returns (nil, existing, ErrDuplicatePhoto)
// so mobile clients can skip uploading redundant bytes.
func (s *PhotoService) CreateUploadSession(
	ctx context.Context,
	userID, albumID uuid.UUID,
	filename, contentType string,
	totalSize int64,
	expectedSHA256 string,
) (*domain.UploadSession, *domain.Photo, error) {
	if cleanHash := strings.ToLower(strings.TrimSpace(expectedSHA256)); cleanHash != "" {
		if existing, err := s.repo.FindPhotoByHash(ctx, userID, cleanHash); err == nil && existing != nil {
			return nil, existing, ErrDuplicatePhoto
		}
	}
	uploadID := uuid.New()
	tempPath := s.fs.UploadTempPath(uploadID)
	if err := os.MkdirAll(filepath.Dir(tempPath), 0755); err != nil {
		return nil, nil, fmt.Errorf("create upload staging dir: %w", err)
	}
	f, err := os.OpenFile(tempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return nil, nil, fmt.Errorf("create upload part file: %w", err)
	}
	_ = f.Close()

	now := time.Now()
	sess := &domain.UploadSession{
		ID:             uploadID,
		UserID:         userID,
		AlbumID:        albumID,
		Filename:       filepath.Base(strings.TrimSpace(filename)),
		ContentType:    strings.TrimSpace(contentType),
		TotalSize:      totalSize,
		UploadedBytes:  0,
		ExpectedSHA256: strings.ToLower(strings.TrimSpace(expectedSHA256)),
		TempPath:       tempPath,
		Status:         "uploading",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if sess.Filename == "" || sess.Filename == "." {
		sess.Filename = uploadID.String()[:8] + ".mp4"
	}
	if err := s.repo.CreateUploadSession(ctx, sess); err != nil {
		_ = os.Remove(tempPath)
		return nil, nil, err
	}
	return sess, nil, nil
}

// GetUploadSession returns the current server-side offset and state for uploadID.
func (s *PhotoService) GetUploadSession(ctx context.Context, userID, uploadID uuid.UUID) (*domain.UploadSession, error) {
	sess, err := s.repo.GetUploadSession(ctx, uploadID, userID)
	if err != nil {
		return nil, ErrUploadSessionNotFound
	}
	if info, serr := os.Stat(sess.TempPath); serr == nil {
		sess.UploadedBytes = info.Size()
	}
	return sess, nil
}

// AppendUploadChunk streams a byte slice starting at offset into the staging file.
func (s *PhotoService) AppendUploadChunk(ctx context.Context, userID, uploadID uuid.UUID, offset int64, body io.Reader, maxTotalBytes int64) (*domain.UploadSession, error) {
	sess, err := s.repo.GetUploadSession(ctx, uploadID, userID)
	if err != nil {
		return nil, ErrUploadSessionNotFound
	}
	unlock := s.lockUploadHash("chunk:" + uploadID.String())
	defer unlock()

	info, serr := os.Stat(sess.TempPath)
	if serr != nil {
		return nil, ErrUploadSessionNotFound
	}
	curSize := info.Size()
	if offset != curSize {
		sess.UploadedBytes = curSize
		return sess, ErrChunkOffsetMismatch
	}
	if maxTotalBytes > 0 && curSize >= maxTotalBytes {
		return sess, fmt.Errorf("upload exceeds maximum size (%d bytes)", maxTotalBytes)
	}

	f, err := os.OpenFile(sess.TempPath, os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, fmt.Errorf("open upload part: %w", err)
	}
	var reader io.Reader = body
	if maxTotalBytes > 0 {
		remaining := maxTotalBytes - curSize + 1
		reader = io.LimitReader(body, remaining)
	}
	written, copyErr := io.Copy(f, reader)
	closeErr := f.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("write upload chunk: %w", copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close upload part: %w", closeErr)
	}
	newSize := curSize + written
	if maxTotalBytes > 0 && newSize > maxTotalBytes {
		_ = os.Truncate(sess.TempPath, curSize)
		return nil, fmt.Errorf("upload exceeds maximum size (%d bytes)", maxTotalBytes)
	}
	sess.UploadedBytes = newSize
	if err := s.repo.UpdateUploadSessionProgress(ctx, uploadID, userID, newSize, "uploading"); err != nil {
		return nil, err
	}
	return sess, nil
}

// CompleteUploadSession validates and promotes the completed staging file into its destination album.
func (s *PhotoService) CompleteUploadSession(ctx context.Context, userID, uploadID uuid.UUID) (*domain.Photo, error) {
	sess, err := s.repo.GetUploadSession(ctx, uploadID, userID)
	if err != nil {
		return nil, ErrUploadSessionNotFound
	}
	unlock := s.lockUploadHash("chunk:" + uploadID.String())
	defer unlock()

	info, serr := os.Stat(sess.TempPath)
	if serr != nil || info.Size() == 0 {
		return nil, fmt.Errorf("upload data missing or empty")
	}
	if sess.TotalSize > 0 && info.Size() != sess.TotalSize {
		sess.UploadedBytes = info.Size()
		return nil, fmt.Errorf("%w: uploaded %d of %d bytes", ErrChunkOffsetMismatch, info.Size(), sess.TotalSize)
	}

	f, err := os.Open(sess.TempPath)
	if err != nil {
		return nil, fmt.Errorf("open staged upload: %w", err)
	}
	photo, upErr := s.UploadPhoto(ctx, userID, sess.AlbumID, f, sess.ContentType, sess.Filename)
	_ = f.Close()
	if upErr != nil && !errors.Is(upErr, ErrDuplicatePhoto) {
		return photo, upErr
	}
	_ = os.Remove(sess.TempPath)
	_ = s.repo.DeleteUploadSession(ctx, uploadID, userID)
	return photo, upErr
}

// AbortUploadSession cancels an in-progress chunked upload and deletes its temporary file.
func (s *PhotoService) AbortUploadSession(ctx context.Context, userID, uploadID uuid.UUID) error {
	sess, err := s.repo.GetUploadSession(ctx, uploadID, userID)
	if err != nil {
		return nil
	}
	_ = os.Remove(sess.TempPath)
	return s.repo.DeleteUploadSession(ctx, uploadID, userID)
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

func toFloat64(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case float32:
		f := float64(n)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	}
	return 0, false
}

func toPositiveInt(v interface{}) (int, bool) {
	f, ok := toFloat64(v)
	if !ok || f <= 0 {
		return 0, false
	}
	return int(math.Round(f)), true
}

// EditPhotoMetadata updates editable metadata fields and client-synced EXIF fields
// (title, description, tags, place, taken_at, camera, make, width, height, gps).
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
	for _, key := range []string{"title", "description", "tags", "place", "taken_at", "camera", "make"} {
		if val, ok := updates[key]; ok {
			photo.Metadata[key] = val
		}
	}
	if w, ok := toPositiveInt(updates["width"]); ok {
		photo.Metadata["width"] = w
	}
	if h, ok := toPositiveInt(updates["height"]); ok {
		photo.Metadata["height"] = h
	}
	if w, okW := toPositiveInt(photo.Metadata["width"]); okW {
		if h, okH := toPositiveInt(photo.Metadata["height"]); okH {
			photo.Metadata["aspect_ratio"] = float64(w) / float64(h)
		}
	}

	if rawGPS, ok := updates["gps"].(map[string]interface{}); ok {
		lat, okLat := toFloat64(rawGPS["lat"])
		lng, okLng := toFloat64(rawGPS["lng"])
		if !okLng {
			lng, okLng = toFloat64(rawGPS["lon"])
		}
		if okLat && okLng && lat >= -90 && lat <= 90 && lng >= -180 && lng <= 180 && (lat != 0 || lng != 0) {
			alt, _ := toFloat64(rawGPS["alt"])
			acc, _ := toFloat64(rawGPS["accuracy"])
			photo.Metadata["gps"] = map[string]interface{}{
				"lat":      lat,
				"lng":      lng,
				"alt":      alt,
				"accuracy": acc,
			}

			loc := map[string]interface{}{
				"lat": lat,
				"lng": lng,
			}
			// Reuse existing address if coordinates match closely; otherwise reverse-geocode.
			if prevLoc, okPrev := photo.Metadata["location"].(map[string]interface{}); okPrev {
				if prevLat, ok1 := toFloat64(prevLoc["lat"]); ok1 {
					if prevLng, ok2 := toFloat64(prevLoc["lng"]); ok2 {
						if math.Abs(prevLat-lat) < 0.001 && math.Abs(prevLng-lng) < 0.001 {
							if addr, _ := prevLoc["address"].(string); addr != "" {
								loc["address"] = addr
							}
						}
					}
				}
			}
			if _, hasAddr := loc["address"]; !hasAddr {
				if placeStr, _ := updates["place"].(string); strings.TrimSpace(placeStr) != "" {
					loc["address"] = strings.TrimSpace(placeStr)
				} else {
					geoCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					addr, geoErr := geocode.ReverseGeocode(geoCtx, lat, lng)
					cancel()
					if geoErr == nil && strings.TrimSpace(addr) != "" {
						loc["address"] = addr
					}
				}
			}
			photo.Metadata["location"] = loc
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
	albumTitle := s.albumFolderName(ctx, albID)
	ext := extFromMIME(safeType)
	if cleanMode == "overwrite" {
		baseName, _ := src.Metadata["title"].(string)
		if t := strings.TrimSpace(title); t != "" {
			baseName = t
		}
		filePath, fileHash, releaseFile, err := s.fs.SaveNamedPhotoWithHashTracked(albumTitle, baseName, ext, src.ID, safeReader)
		if err != nil {
			return nil, err
		}
		defer releaseFile()
		if src.FilePath != "" && src.FilePath != filePath && !s.fs.IsLibraryPath(src.FilePath) {
			_ = s.fs.DeletePhoto(src.FilePath)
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
	copyName := strings.TrimSpace(title)
	if copyName == "" {
		if orig, ok := src.Metadata["title"].(string); ok && strings.TrimSpace(orig) != "" {
			copyName = strings.TrimSpace(orig) + "_edited"
		}
	}
	filePath, fileHash, releaseFile, err := s.fs.SaveNamedPhotoWithHashTracked(albumTitle, copyName, ext, newID, safeReader)
	if err != nil {
		return nil, err
	}
	defer releaseFile()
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
