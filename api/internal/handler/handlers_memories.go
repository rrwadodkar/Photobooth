package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/service"
)

// ListMemorySuggestionsHandler returns auto-curated memory reel suggestions.
func (h *Handler) ListMemorySuggestionsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.MemoryService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "memory service unavailable"})
		return
	}
	suggestions, err := h.MemoryService.SuggestMemories(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to curate memories"})
		return
	}
	respondJSON(w, http.StatusOK, suggestions)
}

// ListMemoriesHandler lists all memory highlight videos created for the user.
func (h *Handler) ListMemoriesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.MemoryService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "memory service unavailable"})
		return
	}
	list, err := h.MemoryService.ListMemories(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list memories"})
		return
	}
	respondJSON(w, http.StatusOK, list)
}

// CreateMemoryHandler starts generating a custom or suggested memory highlight video.
func (h *Handler) CreateMemoryHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.MemoryService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "memory service unavailable"})
		return
	}
	var req service.CreateMemoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	mv, err := h.MemoryService.GenerateMemoryVideo(r.Context(), userID, req)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusAccepted, mv)
}

// AutoGenerateMemoriesHandler curates and queues top memory highlight reels in one click.
func (h *Handler) AutoGenerateMemoriesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.MemoryService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "memory service unavailable"})
		return
	}
	created, err := h.MemoryService.AutoGenerateMemories(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusAccepted, created)
}

// DeleteMemoryHandler deletes a memory video and its rendered MP4 file.
func (h *Handler) DeleteMemoryHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.MemoryService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "memory service unavailable"})
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid memory id"})
		return
	}
	if err := h.MemoryService.DeleteMemory(r.Context(), id, userID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "memory not found"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// StreamMemoryVideoHandler streams the rendered MP4 file (supports HTTP Range + media-scoped ?token=).
func (h *Handler) StreamMemoryVideoHandler(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid memory id"})
		return
	}
	userID, err := authenticatePhotoRequest(h, r)
	if err != nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.MemoryService == nil || h.Storage == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "memory service unavailable"})
		return
	}
	mv, err := h.MemoryService.GetMemory(r.Context(), id, userID)
	if err != nil || mv.Status != "completed" || mv.VideoPath == "" {
		respondError(w, http.StatusNotFound, map[string]string{"error": "memory video not ready"})
		return
	}
	fullPath, err := h.Storage.Resolve(mv.VideoPath)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "video file not found"})
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.FormatInt(fileSize(fullPath), 10))
	http.ServeFile(w, r, fullPath)
}
