package handler

import (
	"encoding/json"
	"net/http"
)

// ScanHandler triggers an immediate library scan into the signed-in user's
// library using their saved library_folder (or optional JSON {"folder": "..."}).
func (h *Handler) ScanHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scanner == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "library scanner is not configured"})
		return
	}
	var req struct {
		Folder string `json:"folder"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	userID := GetUserIDFromContext(r.Context())
	result, err := h.Scanner.ScanNowForUserFolder(r.Context(), userID, req.Folder)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if h.Storage != nil && result.Root != "" {
		h.Storage.AddLibraryRoot(result.Root)
	}
	respondJSON(w, http.StatusAccepted, result)
}

// GetScanStatusHandler returns the active scan job or the most recent completed job.
func (h *Handler) GetScanStatusHandler(w http.ResponseWriter, r *http.Request) {
	if h.Scanner == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "library scanner is not configured"})
		return
	}

	userID := GetUserIDFromContext(r.Context())
	if job := h.Scanner.LatestJobForUser(userID); job != nil {
		respondJSON(w, http.StatusOK, job)
		return
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"status":   "idle",
		"revision": h.Scanner.RevisionForUser(userID),
	})
}
