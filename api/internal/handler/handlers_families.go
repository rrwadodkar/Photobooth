package handler

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/service"
)

func (h *Handler) ensureFamilyService(w http.ResponseWriter) *service.FamilyService {
	if h.FamilyService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "family service not configured"})
		return nil
	}
	return h.FamilyService
}

// ListFamiliesHandler returns all families owned by the authenticated user.
func (h *Handler) ListFamiliesHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	families, err := svc.ListFamilies(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list families"})
		return
	}
	respondJSON(w, http.StatusOK, families)
}

// CreateFamilyHandler creates a new family and optionally links initial person IDs.
func (h *Handler) CreateFamilyHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		PersonIDs   []string `json:"person_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	var memberIDs []uuid.UUID
	for _, raw := range req.PersonIDs {
		if id, err := uuid.Parse(raw); err == nil {
			memberIDs = append(memberIDs, id)
		}
	}
	fam, err := svc.CreateFamily(r.Context(), userID, req.Name, req.Description, memberIDs)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusCreated, fam)
}

// GetFamilyHandler returns a single family along with all photos tagged with its members.
func (h *Handler) GetFamilyHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	famID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family id"})
		return
	}
	fam, err := svc.GetFamily(r.Context(), userID, famID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "family not found"})
		return
	}
	photos, err := svc.PhotosByFamily(r.Context(), userID, famID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load family photos"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"family": fam,
		"photos": photos,
	})
}

// ListFamilyPhotosHandler returns all photos where any member of the family is tagged.
func (h *Handler) ListFamilyPhotosHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	famID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family id"})
		return
	}
	if _, err := svc.GetFamily(r.Context(), userID, famID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "family not found"})
		return
	}
	photos, err := svc.PhotosByFamily(r.Context(), userID, famID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load family photos"})
		return
	}
	respondJSON(w, http.StatusOK, photos)
}

// DeleteFamilyHandler deletes a user-owned family (preserving people & photos).
func (h *Handler) DeleteFamilyHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	famID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family id"})
		return
	}
	if err := svc.DeleteFamily(r.Context(), userID, famID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "family not found"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// AddFamilyMemberHandler adds an existing person to a family.
func (h *Handler) AddFamilyMemberHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	famID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family id"})
		return
	}
	var req struct {
		PersonID string `json:"person_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	personID, err := uuid.Parse(req.PersonID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person_id"})
		return
	}
	fam, err := svc.AddMember(r.Context(), userID, famID, personID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, fam)
}

// RemoveFamilyMemberHandler removes a person from a family.
func (h *Handler) RemoveFamilyMemberHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	vars := mux.Vars(r)
	famID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family id"})
		return
	}
	personID, err := uuid.Parse(vars["personID"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person id"})
		return
	}
	fam, err := svc.RemoveMember(r.Context(), userID, famID, personID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, fam)
}
