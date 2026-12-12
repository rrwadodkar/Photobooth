package handler

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// ListAllPhotosHandler returns every photo owned by the authenticated user
// across all albums, ordered by created_at ascending. Each photo is enriched
// with a serving URL at metadata.url (same shape as the album listing).
// Requires a valid JWT bearer token; the album scope is the authenticated
// user, not a path parameter.
func (h *Handler) ListAllPhotosHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	photos, err := h.PhotoService.ListPhotosByUserID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to retrieve photos"})
		return
	}

	respondJSON(w, http.StatusOK, paginatePhotos(photos, r))
}

// DeletePhotoHandler deletes a photo and its tags/detected faces, then removes
// the stored file (unless it is a read-only library reference). Requires a
// valid JWT bearer token and ownership of the photo.
func (h *Handler) DeletePhotoHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo ID"})
		return
	}

	permanent := r.URL.Query().Get("permanent") == "true"
	if err := h.PhotoService.DeletePhoto(r.Context(), photoID, userID, permanent); err != nil {
		if err.Error() == "unauthorized access" {
			respondError(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		if strings.Contains(err.Error(), "not found") {
			respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found"})
			return
		}
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to delete photo"})
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"message": "photo deleted successfully"})
}
