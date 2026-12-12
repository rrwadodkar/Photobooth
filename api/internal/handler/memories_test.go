package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/service"
	"photobooth-api/pkg/storage"
)

type memoriesHandlerStubRepo struct {
	repository.Repository
	mv     *domain.MemoryVideo
	photos []*domain.Photo
}

func (r *memoriesHandlerStubRepo) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	return r.photos, nil
}

func (r *memoriesHandlerStubRepo) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
	return nil, nil
}

func (r *memoriesHandlerStubRepo) ListPeople(ctx context.Context, userID uuid.UUID) ([]*domain.Person, error) {
	return nil, nil
}

func (r *memoriesHandlerStubRepo) ListMemoryVideosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.MemoryVideo, error) {
	return []*domain.MemoryVideo{r.mv}, nil
}

func (r *memoriesHandlerStubRepo) GetMemoryVideoByID(ctx context.Context, id, userID uuid.UUID) (*domain.MemoryVideo, error) {
	return r.mv, nil
}

func TestMemoryHandlers_ListAndStreamVideo(t *testing.T) {
	base := t.TempDir()
	store, err := storage.NewFileSystemManager(base)
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	vidID := uuid.New()
	videoPath := filepath.Join(base, "sample.mp4")
	if err := os.WriteFile(videoPath, []byte("fake-mp4-bytes"), 0600); err != nil {
		t.Fatal(err)
	}

	repo := &memoriesHandlerStubRepo{
		mv: &domain.MemoryVideo{
			ID:        vidID,
			UserID:    userID,
			Title:     "Trip",
			Status:    "completed",
			VideoPath: videoPath,
		},
	}
	h := &Handler{
		Storage:       store,
		MemoryService: service.NewMemoryService(repo, nil, store),
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/memories", nil)
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	rec := httptest.NewRecorder()
	h.ListMemoriesHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ListMemories status = %d", rec.Code)
	}
	var list []domain.MemoryVideo
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) != 1 || list[0].VideoURL == "" {
		t.Fatalf("unexpected ListMemories body: %s", rec.Body.String())
	}

	tok, err := service.JWTGenerateMediaToken(userID)
	if err != nil {
		t.Fatal(err)
	}
	sreq := httptest.NewRequest(http.MethodGet, "/api/v1/memories/"+vidID.String()+"/video?token="+tok, nil)
	sreq = mux.SetURLVars(sreq, map[string]string{"id": vidID.String()})
	srec := httptest.NewRecorder()
	h.StreamMemoryVideoHandler(srec, sreq)
	if srec.Code != http.StatusOK || srec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("StreamMemoryVideo status=%d type=%q", srec.Code, srec.Header().Get("Content-Type"))
	}
	if srec.Body.String() != "fake-mp4-bytes" {
		t.Errorf("unexpected video bytes: %q", srec.Body.String())
	}
}
