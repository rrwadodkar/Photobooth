package handler

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// ListFamilyGroupsHandler returns all family groups owned by the authenticated user.
func (h *Handler) ListFamilyGroupsHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	groups, err := svc.ListFamilyGroups(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list family groups"})
		return
	}
	respondJSON(w, http.StatusOK, groups)
}

// CreateFamilyGroupHandler creates a new family group and optionally links initial families.
func (h *Handler) CreateFamilyGroupHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	var req struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		FamilyIDs   []string `json:"family_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	var famIDs []uuid.UUID
	for _, raw := range req.FamilyIDs {
		if id, err := uuid.Parse(raw); err == nil {
			famIDs = append(famIDs, id)
		}
	}
	grp, err := svc.CreateFamilyGroup(r.Context(), userID, req.Name, req.Description, famIDs)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusCreated, grp)
}

// GetFamilyGroupHandler returns a single family group along with all photos across its member families.
func (h *Handler) GetFamilyGroupHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	groupID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family group id"})
		return
	}
	grp, err := svc.GetFamilyGroup(r.Context(), userID, groupID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "family group not found"})
		return
	}
	photos, err := svc.PhotosByFamilyGroup(r.Context(), userID, groupID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load family group photos"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"group":  grp,
		"photos": photos,
	})
}

// ListFamilyGroupPhotosHandler returns all photos where any member of any family in the group is tagged.
func (h *Handler) ListFamilyGroupPhotosHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	groupID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family group id"})
		return
	}
	if _, err := svc.GetFamilyGroup(r.Context(), userID, groupID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "family group not found"})
		return
	}
	photos, err := svc.PhotosByFamilyGroup(r.Context(), userID, groupID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load family group photos"})
		return
	}
	respondJSON(w, http.StatusOK, photos)
}

// DeleteFamilyGroupHandler deletes a user-owned family group (preserving constituent families & people).
func (h *Handler) DeleteFamilyGroupHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	groupID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family group id"})
		return
	}
	if err := svc.DeleteFamilyGroup(r.Context(), userID, groupID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "family group not found"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// AddFamilyToGroupHandler adds an existing family to a family group.
func (h *Handler) AddFamilyToGroupHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	groupID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family group id"})
		return
	}
	var req struct {
		FamilyID string `json:"family_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	familyID, err := uuid.Parse(req.FamilyID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family_id"})
		return
	}
	grp, err := svc.AddFamilyToGroup(r.Context(), userID, groupID, familyID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, grp)
}

// RemoveFamilyFromGroupHandler removes a family from a family group.
func (h *Handler) RemoveFamilyFromGroupHandler(w http.ResponseWriter, r *http.Request) {
	svc := h.ensureFamilyService(w)
	if svc == nil {
		return
	}
	userID := GetUserIDFromContext(r.Context())
	vars := mux.Vars(r)
	groupID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family group id"})
		return
	}
	familyID, err := uuid.Parse(vars["familyID"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid family id"})
		return
	}
	grp, err := svc.RemoveFamilyFromGroup(r.Context(), userID, groupID, familyID)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, grp)
}
