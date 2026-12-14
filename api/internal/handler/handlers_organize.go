package handler

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/service"
)

// ScanDuplicatesHandler scans the authenticated user's active library for exact SHA-256 duplicates.
func (h *Handler) ScanDuplicatesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.OrganizeService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "organize service unavailable"})
		return
	}
	report, err := h.OrganizeService.ScanDuplicates(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "duplicate scan failed"})
		return
	}
	respondJSON(w, http.StatusOK, report)
}

// TrashDuplicatesHandler moves selected (or all redundant) duplicate photos to Trash.
func (h *Handler) TrashDuplicatesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.OrganizeService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "organize service unavailable"})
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
	trashed, err := h.OrganizeService.TrashDuplicates(r.Context(), userID, ids)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to trash duplicates"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"trashed": trashed})
}

// PreviewOrganizeHandler dry-runs Auto-Organize (Place / Timeline Months / Both).
func (h *Handler) PreviewOrganizeHandler(w http.ResponseWriter, r *http.Request) {
	h.handleOrganize(w, r, true)
}

// RunOrganizeHandler creates Place/Month albums and migrates photos into them.
func (h *Handler) RunOrganizeHandler(w http.ResponseWriter, r *http.Request) {
	h.handleOrganize(w, r, false)
}

func (h *Handler) handleOrganize(w http.ResponseWriter, r *http.Request, dryRun bool) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.OrganizeService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "organize service unavailable"})
		return
	}
	var req service.OrganizeRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	var (
		res *service.OrganizeResult
		err error
	)
	if dryRun {
		res, err = h.OrganizeService.PreviewOrganize(r.Context(), userID, req)
	} else {
		res, err = h.OrganizeService.RunOrganize(r.Context(), userID, req)
	}
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

// --- Trips Handlers ---

func (h *Handler) ListTripsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.OrganizeService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "organize service unavailable"})
		return
	}
	trips, err := h.OrganizeService.ListTrips(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load trips"})
		return
	}
	respondJSON(w, http.StatusOK, trips)
}

func (h *Handler) PreviewTripHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.OrganizeService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "organize service unavailable"})
		return
	}
	var req service.TripRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	prev, err := h.OrganizeService.PreviewTrip(r.Context(), userID, req)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, prev)
}

func (h *Handler) CreateTripHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.OrganizeService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "organize service unavailable"})
		return
	}
	var req service.TripRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	res, err := h.OrganizeService.CreateTrip(r.Context(), userID, req)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusCreated, res)
}

func (h *Handler) SyncTripHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	tripID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid trip id"})
		return
	}
	moveFiles := r.URL.Query().Get("move_files") != "false"
	res, err := h.OrganizeService.SyncTrip(r.Context(), userID, tripID, moveFiles)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

func (h *Handler) DeleteTripHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	tripID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid trip id"})
		return
	}
	delAlb := r.URL.Query().Get("delete_album") == "true"
	if err := h.OrganizeService.DeleteTrip(r.Context(), userID, tripID, delAlb); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
