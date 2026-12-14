package handler

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

// GetSpamAlbumHandler returns the virtual smart Spam album along with flagged photos.
func (h *Handler) GetSpamAlbumHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.SpamService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "spam classifier unavailable"})
		return
	}
	photos, err := h.SpamService.ListSpam(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load spam album"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"album": map[string]interface{}{
			"id":          "spam",
			"title":       "Spam",
			"description": "Memes, screenshots, receipts, and images with no detected faces. Original albums remain untouched until moved to Trash.",
			"virtual":     true,
			"count":       len(photos),
		},
		"photos": photos,
	})
}

// ScanSpamAlbumHandler scans the authenticated user's active images and updates spam flags.
func (h *Handler) ScanSpamAlbumHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.SpamService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "spam classifier unavailable"})
		return
	}
	summary, err := h.SpamService.ScanUser(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "spam scan failed"})
		return
	}
	photos, err := h.SpamService.ListSpam(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list spam photos"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"summary": summary,
		"photos":  photos,
	})
}

// MarkNotSpamHandler whitelists one or more photos so they stay out of Spam.
func (h *Handler) MarkNotSpamHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.SpamService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "spam classifier unavailable"})
		return
	}
	var req struct {
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	ids := make([]uuid.UUID, 0, len(req.PhotoIDs))
	for _, raw := range req.PhotoIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
			return
		}
		ids = append(ids, id)
	}
	updated, err := h.SpamService.MarkNotSpam(r.Context(), userID, ids)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to mark photos as not spam"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"updated": updated})
}

// MoveSpamToTrashHandler soft-deletes selected spam items (or all spam items when photo_ids is empty).
func (h *Handler) MoveSpamToTrashHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.SpamService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "spam classifier unavailable"})
		return
	}
	var req struct {
		PhotoIDs []string `json:"photo_ids"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	}
	ids := make([]uuid.UUID, 0, len(req.PhotoIDs))
	for _, raw := range req.PhotoIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
			return
		}
		ids = append(ids, id)
	}
	trashed, err := h.SpamService.MoveToTrash(r.Context(), userID, ids)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to move spam photos to trash"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"trashed": trashed})
}
