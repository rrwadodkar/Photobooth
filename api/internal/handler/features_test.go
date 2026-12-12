package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/service"
)

type featuresHandlerStubRepo struct {
	repository.Repository
	photo  *domain.Photo
	album  *domain.Album
	share  *domain.AlbumShare
	search []*domain.Photo
}

func (r *featuresHandlerStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	return r.photo, nil
}

func (r *featuresHandlerStubRepo) SetPhotoFavorite(ctx context.Context, id, userID uuid.UUID, favorite bool) error {
	r.photo.IsFavorite = favorite
	return nil
}

func (r *featuresHandlerStubRepo) SearchPhotos(ctx context.Context, userID uuid.UUID, filter domain.PhotoSearchFilter) ([]*domain.Photo, error) {
	return r.search, nil
}

func (r *featuresHandlerStubRepo) GetAlbumShareByToken(ctx context.Context, token string) (*domain.AlbumShare, error) {
	return r.share, nil
}

func (r *featuresHandlerStubRepo) GetAlbumByID(ctx context.Context, id uuid.UUID) (*domain.Album, error) {
	return r.album, nil
}

func (r *featuresHandlerStubRepo) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	return []*domain.Photo{r.photo}, nil
}

func TestFeatureHandlers_FavoriteSearchAndShare(t *testing.T) {
	userID := uuid.New()
	albumID := uuid.New()
	photoID := uuid.New()
	photo := &domain.Photo{ID: photoID, UserID: userID, AlbumID: &albumID, Metadata: map[string]interface{}{}}

	repo := &featuresHandlerStubRepo{
		photo:  photo,
		album:  &domain.Album{ID: albumID, UserID: userID, Title: "Summer"},
		share:  &domain.AlbumShare{AlbumID: albumID, UserID: userID, Token: "tok123"},
		search: []*domain.Photo{photo},
	}
	h := &Handler{
		PhotoService: service.NewPhotoService(repo, nil, nil),
		AlbumService: service.NewAlbumService(repo),
	}

	// 1. Toggle favorite
	req := httptest.NewRequest(http.MethodPost, "/api/v1/photos/"+photoID.String()+"/favorite", nil)
	req = mux.SetURLVars(req, map[string]string{"id": photoID.String()})
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	rec := httptest.NewRecorder()
	h.ToggleFavoriteHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ToggleFavorite status = %d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var favResp map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &favResp)
	if favResp["is_favorite"] != true {
		t.Errorf("is_favorite = %v, want true", favResp["is_favorite"])
	}

	// 2. Search
	sreq := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=beach&favorite=true", nil)
	sreq = sreq.WithContext(context.WithValue(sreq.Context(), userIDContextKey, userID))
	srec := httptest.NewRecorder()
	h.SearchPhotosHandler(srec, sreq)
	if srec.Code != http.StatusOK {
		t.Fatalf("Search status = %d, want 200", srec.Code)
	}

	// 3. Batch invalid action
	breq := httptest.NewRequest(http.MethodPost, "/api/v1/photos/batch", bytes.NewBufferString(`{"action":"invalid","photo_ids":[]}`))
	breq = breq.WithContext(context.WithValue(breq.Context(), userIDContextKey, userID))
	brec := httptest.NewRecorder()
	h.BatchPhotosHandler(brec, breq)
	if brec.Code != http.StatusOK { // empty photo_ids returns 200 with affected=0
		t.Fatalf("Batch empty status = %d, want 200", brec.Code)
	}

	// 4. Public shared album
	shreq := httptest.NewRequest(http.MethodGet, "/api/v1/share/tok123", nil)
	shreq = mux.SetURLVars(shreq, map[string]string{"token": "tok123"})
	shrec := httptest.NewRecorder()
	h.GetSharedAlbumHandler(shrec, shreq)
	if shrec.Code != http.StatusOK {
		t.Fatalf("GetSharedAlbum status = %d, want 200 (%s)", shrec.Code, shrec.Body.String())
	}
}
