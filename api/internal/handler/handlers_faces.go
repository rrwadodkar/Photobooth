package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// AutotagPhotoHandler triggers automatic face detection + matching on a photo.
// It returns a summary of how many faces were found, how many were auto-tagged,
// and how many remain unidentified (offered for one-click assign).
func (h *Handler) AutotagPhotoHandler(w http.ResponseWriter, r *http.Request) {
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
	res, err := h.FaceService.AutotagPhoto(r.Context(), userID, photoID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

// ListDetectedFacesHandler returns all auto-detected faces for a photo, with
// the matched person joined (person_id null when unidentified).
func (h *Handler) ListDetectedFacesHandler(w http.ResponseWriter, r *http.Request) {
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
	faces, err := h.FaceService.ListDetectedFacesForPhoto(r.Context(), userID, photoID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list detected faces"})
		return
	}
	respondJSON(w, http.StatusOK, faces)
}

// AssignDetectedFaceHandler performs a one-click assign: tags a detected face
// box to a person (no box drawing) and enrolls the face so future photos
// auto-identify this person.
func (h *Handler) AssignDetectedFaceHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	vars := mux.Vars(r)
	photoID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	faceID, err := uuid.Parse(vars["faceID"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid face id"})
		return
	}
	var req struct {
		PersonID uuid.UUID `json:"person_id"`
	}
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if req.PersonID == uuid.Nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "person_id is required"})
		return
	}
	tag, err := h.FaceService.AssignDetectedFace(r.Context(), userID, photoID, faceID, req.PersonID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, tag)
}

// EnrollFacesHandler performs a "known faces" import: accepts multiple image
// files (multipart, field "files") and enrolls every detected face in them as
// references for the person in the path. It then backfills all of the user's
// existing photos so they auto-tag with the new references. Returns counts.
func (h *Handler) EnrollFacesHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	personID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person id"})
		return
	}
	// Verify the person belongs to the user.
	if _, err := h.PersonService.GetPerson(r.Context(), personID, userID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "person not found"})
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil { // up to 64 MB in memory+tmp
		respondError(w, http.StatusBadRequest, map[string]string{"error": "failed to read upload"})
		return
	}
	defer r.MultipartForm.RemoveAll()

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "no files provided (field 'files')"})
		return
	}
	images := make([][]byte, 0, len(files))
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		data, rerr := io.ReadAll(f)
		f.Close()
		if rerr != nil {
			continue
		}
		images = append(images, data)
	}
	if len(images) == 0 {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "no readable images"})
		return
	}

	enrolled, err := h.FaceService.EnrollFacesFromImages(r.Context(), userID, personID, images)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	matched, _ := h.FaceService.MatchUnidentifiedFaces(r.Context(), userID)
	scanned, _ := h.FaceService.BackfillUserPhotos(r.Context(), userID)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"person_id":        personID,
		"images":           len(images),
		"faces_enrolled":   enrolled,
		"auto_matched":     matched,
		"photos_rescanned": scanned,
	})
}

// BackfillHandler re-runs automatic matching on all of the user's existing
// photos (useful after adding references another way). Returns photos rescanned.
func (h *Handler) BackfillHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if r.URL.Query().Get("async") == "1" {
		go func() {
			_, _ = h.FaceService.BackfillUserPhotos(context.Background(), userID)
		}()
		respondJSON(w, http.StatusAccepted, map[string]interface{}{"status": "started"})
		return
	}
	scanned, err := h.FaceService.BackfillUserPhotos(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"photos_rescanned": scanned})
}
