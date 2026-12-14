package handler

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/service"
)

func paginatePhotos(photos []*domain.Photo, r *http.Request) []*domain.Photo {
	if r == nil {
		return photos
	}
	q := r.URL.Query()
	rawLimit := q.Get("limit")
	rawOffset := q.Get("offset")
	if rawLimit == "" && rawOffset == "" {
		return photos
	}
	offset := 0
	if rawOffset != "" {
		if v, err := strconv.Atoi(rawOffset); err == nil && v > 0 {
			offset = v
		}
	}
	if offset >= len(photos) {
		return []*domain.Photo{}
	}
	limit := len(photos) - offset
	if rawLimit != "" {
		if v, err := strconv.Atoi(rawLimit); err == nil && v > 0 && v < limit {
			limit = v
		}
	}
	return photos[offset : offset+limit]
}

// HealthzHandler reports process liveness.
func (h *Handler) HealthzHandler(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ReadyzHandler verifies database/backing service readiness.
func (h *Handler) ReadyzHandler(w http.ResponseWriter, r *http.Request) {
	if h.ReadyCheck != nil {
		if err := h.ReadyCheck(r.Context()); err != nil {
			respondError(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready", "error": err.Error()})
			return
		}
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// ToggleFavoriteHandler flips is_favorite on a photo owned by the user.
func (h *Handler) ToggleFavoriteHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	fav, err := h.PhotoService.ToggleFavorite(r.Context(), photoID, userID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":          photoID,
		"is_favorite": fav,
	})
}

// ListTrashHandler returns all soft-deleted photos in the user's trash.
func (h *Handler) ListTrashHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photos, err := h.PhotoService.ListTrashedPhotos(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list trash"})
		return
	}
	respondJSON(w, http.StatusOK, photos)
}

// RestorePhotoHandler restores a trashed photo back to the library.
func (h *Handler) RestorePhotoHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	if err := h.PhotoService.RestorePhoto(r.Context(), photoID, userID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found in trash"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"message": "photo restored"})
}

// BatchPhotosHandler applies a bulk action across selected photo IDs.
func (h *Handler) BatchPhotosHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		Action   string      `json:"action"`
		PhotoIDs []uuid.UUID `json:"photo_ids"`
		AlbumID  *uuid.UUID  `json:"album_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	count, err := h.PhotoService.BatchAction(r.Context(), userID, req.Action, req.PhotoIDs, req.AlbumID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"action":   req.Action,
		"affected": count,
	})
}

// DownloadPhotosZipHandler streams selected photos as a ZIP archive.
func (h *Handler) DownloadPhotosZipHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		PhotoIDs []uuid.UUID `json:"photo_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.PhotoIDs) == 0 {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "photo_ids is required"})
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="photobooth-export.zip"`)
	zw := zip.NewWriter(w)
	defer zw.Close()

	usedNames := make(map[string]int)
	for i, pid := range req.PhotoIDs {
		photo, err := h.PhotoService.GetPhotoByID(r.Context(), pid)
		if err != nil || photo.UserID != userID || photo.DeletedAt != nil {
			continue
		}
		fullPath, err := h.Storage.Resolve(photo.FilePath)
		if err != nil {
			continue
		}
		f, err := os.Open(fullPath)
		if err != nil {
			continue
		}
		ext := filepath.Ext(fullPath)
		if ext == "" {
			ext = ".jpg"
		}
		name := fmt.Sprintf("photo-%d%s", i+1, ext)
		if base := filepath.Base(fullPath); base != "" && base != photo.ID.String() {
			name = base
		}
		usedNames[name]++
		if usedNames[name] > 1 {
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), usedNames[name], ext)
		}
		entry, err := zw.Create(name)
		if err == nil {
			_, _ = io.Copy(entry, f)
		}
		f.Close()
	}
}

// BackfillMetadataHandler retries AI/EXIF processing on pending/failed photos,
// or syncs EXIF + reverse-geocoded places across existing photos when mode=exif.
func (h *Handler) BackfillMetadataHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.TagService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "metadata service unavailable"})
		return
	}
	exifOnly := r.URL.Query().Get("mode") == "exif"
	runBackfill := func(ctx context.Context) (int, error) {
		if exifOnly {
			return h.TagService.SyncExifMetadata(ctx, userID)
		}
		return h.TagService.BackfillMetadata(ctx, userID)
	}
	if r.URL.Query().Get("async") == "1" {
		go func() {
			_, _ = runBackfill(context.Background())
		}()
		respondJSON(w, http.StatusAccepted, map[string]interface{}{"status": "started"})
		return
	}
	count, err := runBackfill(r.Context())
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"photos_processed": count})
}

// SearchPhotosHandler performs server-side search across metadata, tags, people, albums, and dates.
func (h *Handler) SearchPhotosHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	q := r.URL.Query()
	filter := domain.PhotoSearchFilter{
		Query:     q.Get("q"),
		Favorites: q.Get("favorite") == "true",
	}
	if raw := q.Get("person_id"); raw != "" {
		if id, err := uuid.Parse(raw); err == nil {
			filter.PersonID = &id
		}
	}
	if raw := q.Get("album_id"); raw != "" {
		if id, err := uuid.Parse(raw); err == nil {
			filter.AlbumID = &id
		}
	}
	if raw := q.Get("from"); raw != "" {
		if t, err := time.Parse("2006-01-02", raw); err == nil {
			filter.From = &t
		}
	}
	if raw := q.Get("to"); raw != "" {
		if t, err := time.Parse("2006-01-02", raw); err == nil {
			end := t.Add(24*time.Hour - time.Second)
			filter.To = &end
		}
	}

	photos, err := h.PhotoService.SearchPhotos(r.Context(), userID, filter)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "search failed"})
		return
	}
	respondJSON(w, http.StatusOK, paginatePhotos(photos, r))
}

// EmptyTrashHandler permanently deletes all soft-deleted photos owned by the user.
func (h *Handler) EmptyTrashHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	deleted, err := h.PhotoService.EmptyTrash(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to empty trash"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"deleted": deleted})
}

// EditPhotoMetadataHandler updates user-editable metadata fields on a photo.
func (h *Handler) EditPhotoMetadataHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	var updates map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&updates); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	photo, err := h.PhotoService.EditPhotoMetadata(r.Context(), photoID, userID, updates)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, photo)
}

// SaveEditedPhotoHandler saves edited image bytes from the built-in studio editor
// either as a new copy (mode=copy) or overwriting the existing photo (mode=overwrite).
func (h *Handler) SaveEditedPhotoHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 40<<20)
	if err := r.ParseMultipartForm(40 << 20); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart form"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "missing 'file' part"})
		return
	}
	defer file.Close()

	mode := r.FormValue("mode")
	if mode == "" {
		mode = r.URL.Query().Get("mode")
	}
	title := r.FormValue("title")
	photo, err := h.PhotoService.SaveEditedPhoto(
		r.Context(),
		userID,
		photoID,
		mode,
		title,
		header.Header.Get("Content-Type"),
		file,
	)
	if err != nil {
		if errors.Is(err, service.ErrUnsupportedImageType) {
			respondError(w, http.StatusUnsupportedMediaType, map[string]string{"error": err.Error()})
			return
		}
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	status := http.StatusCreated
	if mode == "overwrite" {
		status = http.StatusOK
	}
	respondJSON(w, status, photo)
}

// RetryPhotoMetadataHandler forces re-processing of AI tags and EXIF for a single photo.
func (h *Handler) RetryPhotoMetadataHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	photo, err := h.PhotoService.GetPhotoByID(r.Context(), photoID)
	if err != nil || photo.UserID != userID {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found"})
		return
	}
	if h.TagService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "metadata service unavailable"})
		return
	}
	if err := h.TagService.ProcessMetadata(r.Context(), photoID, true); err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	updated, err := h.PhotoService.GetPhotoByID(r.Context(), photoID)
	if err != nil {
		respondJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	respondJSON(w, http.StatusOK, updated)
}

// PersonAvatarHandler serves a cropped JPEG face avatar for a person (or 404 if none exists).
func (h *Handler) PersonAvatarHandler(w http.ResponseWriter, r *http.Request) {
	personID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person id"})
		return
	}
	userID, err := authenticatePhotoRequest(h, r)
	if err != nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.FaceService == nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "avatar unavailable"})
		return
	}
	avatarPath, err := h.FaceService.GetPersonAvatar(r.Context(), personID, userID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "no face avatar found"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.FormatInt(fileSize(avatarPath), 10))
	http.ServeFile(w, r, avatarPath)
}

// DetectedFaceCropHandler serves a cropped JPEG thumbnail for a detected face.
func (h *Handler) DetectedFaceCropHandler(w http.ResponseWriter, r *http.Request) {
	faceID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid face id"})
		return
	}
	userID, err := authenticatePhotoRequest(h, r)
	if err != nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.FaceService == nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "face crop unavailable"})
		return
	}
	cropPath, err := h.FaceService.GetDetectedFaceCrop(r.Context(), faceID, userID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "face crop not found"})
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.FormatInt(fileSize(cropPath), 10))
	http.ServeFile(w, r, cropPath)
}

// RenamePersonHandler renames an existing person in the directory.
func (h *Handler) RenamePersonHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person id"})
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	person, err := h.PersonService.RenamePerson(r.Context(), id, userID, req.Name)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, person)
}

// MergePeopleHandler merges source_id into target_id for the authenticated user.
func (h *Handler) MergePeopleHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		SourceID uuid.UUID `json:"source_id"`
		TargetID uuid.UUID `json:"target_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if err := h.PersonService.MergePeople(r.Context(), userID, req.SourceID, req.TargetID); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"message": "people merged"})
}

// ClusterFacesHandler groups unidentified faces across the library into clusters.
func (h *Handler) ClusterFacesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	clusters, err := h.FaceService.ClusterUnidentifiedFaces(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to cluster faces"})
		return
	}
	respondJSON(w, http.StatusOK, clusters)
}

// AssignFaceClusterHandler assigns a batch of detected face IDs to a person.
func (h *Handler) AssignFaceClusterHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		PersonID uuid.UUID   `json:"person_id"`
		FaceIDs  []uuid.UUID `json:"face_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if req.PersonID == uuid.Nil || len(req.FaceIDs) == 0 {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "person_id and face_ids are required"})
		return
	}
	assigned, autoMatched, err := h.FaceService.AssignCluster(r.Context(), userID, req.FaceIDs, req.PersonID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{
		"assigned":     assigned,
		"auto_matched": autoMatched,
	})
}

// MatchUnidentifiedFacesHandler matches unidentified faces against enrolled people using stored embeddings.
func (h *Handler) MatchUnidentifiedFacesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	matched, err := h.FaceService.MatchUnidentifiedFaces(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to auto-match faces"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"matched": matched})
}

// CreateAlbumShareHandler generates or returns a public share link for an album.
func (h *Handler) CreateAlbumShareHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	albumID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album id"})
		return
	}
	share, err := h.AlbumService.CreateShare(r.Context(), albumID, userID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, share)
}

// RevokeAlbumShareHandler revokes all public share links for an album.
func (h *Handler) RevokeAlbumShareHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	albumID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album id"})
		return
	}
	if err := h.AlbumService.RevokeShare(r.Context(), albumID, userID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GetSharedAlbumHandler is a public read-only endpoint returning a shared album + photos.
func (h *Handler) GetSharedAlbumHandler(w http.ResponseWriter, r *http.Request) {
	token := mux.Vars(r)["token"]
	album, photos, err := h.AlbumService.GetSharedAlbum(r.Context(), token)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "shared album not found"})
		return
	}
	outPhotos := make([]map[string]interface{}, 0, len(photos))
	for _, p := range photos {
		outPhotos = append(outPhotos, map[string]interface{}{
			"id":         p.ID,
			"album_id":   p.AlbumID,
			"metadata":   p.Metadata,
			"created_at": p.CreatedAt,
			"url":        fmt.Sprintf("/api/v1/share/%s/photos/%s", token, p.ID),
			"thumb_url":  fmt.Sprintf("/api/v1/share/%s/photos/%s?size=thumb", token, p.ID),
		})
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"album":  album,
		"photos": outPhotos,
	})
}

// GetSharedPhotoHandler serves an image belonging to a publicly shared album.
func (h *Handler) GetSharedPhotoHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	token := vars["token"]
	photoID, err := uuid.Parse(vars["photoID"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	album, photos, err := h.AlbumService.GetSharedAlbum(r.Context(), token)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "shared album not found"})
		return
	}
	var target *domain.Photo
	for _, p := range photos {
		if p.ID == photoID && p.AlbumID != nil && *p.AlbumID == album.ID {
			target = p
			break
		}
	}
	if target == nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found in shared album"})
		return
	}
	h.servePhotoFile(w, r, target, r.URL.Query().Get("size"))
}
