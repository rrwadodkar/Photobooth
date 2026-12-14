package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/service"
	"photobooth-api/pkg/storage"
)

// photosAllStubRepo implements only the method the handler needs; the embedded
// Repository interface satisfies the full shape without a database.
type photosAllStubRepo struct {
	repository.Repository
	photos []*domain.Photo
}

func (s *photosAllStubRepo) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	return s.photos, nil
}

func TestListAllPhotosHandlerReturnsUserPhotosWithURL(t *testing.T) {
	userID := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	photoID := uuid.MustParse("66666666-6666-6666-6666-666666666666")

	h := &Handler{PhotoService: service.NewPhotoService(
		&photosAllStubRepo{photos: []*domain.Photo{{ID: photoID, UserID: userID}}}, nil, nil,
	)}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/photos", nil)
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	rec := httptest.NewRecorder()
	h.ListAllPhotosHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
	}

	var body []map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 1 {
		t.Fatalf("got %d photos, want 1", len(body))
	}
	meta, ok := body[0]["metadata"].(map[string]interface{})
	if !ok {
		t.Fatalf("metadata missing or not an object: %v", body[0]["metadata"])
	}
	if got := meta["url"]; got != "/api/v1/photos/"+photoID.String() {
		t.Errorf("metadata.url = %v, want %q", got, "/api/v1/photos/"+photoID.String())
	}
	if body[0]["id"] != photoID.String() {
		t.Errorf("id = %v, want %s", body[0]["id"], photoID)
	}
}

func TestListAllPhotosHandlerRequiresAuthenticatedUser(t *testing.T) {
	h := &Handler{PhotoService: service.NewPhotoService(&photosAllStubRepo{}, nil, nil)}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/photos", nil)
	rec := httptest.NewRecorder()
	h.ListAllPhotosHandler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusUnauthorized, rec.Body.String())
	}
}

type photoEditStubRepo struct {
	repository.Repository
	photos map[uuid.UUID]*domain.Photo
}

func (s *photoEditStubRepo) GetAlbumByID(ctx context.Context, id uuid.UUID) (*domain.Album, error) {
	return &domain.Album{ID: id, Title: "Test Album"}, nil
}

func (s *photoEditStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	p, ok := s.photos[id]
	if !ok {
		return nil, errStubNotFound
	}
	return p, nil
}

func (s *photoEditStubRepo) CreatePhoto(ctx context.Context, photo *domain.Photo) error {
	s.photos[photo.ID] = photo
	return nil
}

func (s *photoEditStubRepo) UpdatePhotoFile(ctx context.Context, photoID, userID uuid.UUID, filePath, fileHash string, metadata map[string]interface{}, updatedAt time.Time) error {
	p, ok := s.photos[photoID]
	if !ok || p.UserID != userID {
		return errStubNotFound
	}
	p.FilePath = filePath
	p.FileHash = fileHash
	p.Metadata = metadata
	p.UpdatedAt = updatedAt
	return nil
}

func makeSamplePNGBytes(t *testing.T, r, g, b uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			img.Set(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSaveEditedPhotoHandler_CopyAndOverwrite(t *testing.T) {
	store, err := storage.NewFileSystemManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	albumID := uuid.New()
	photoID := uuid.New()
	srcPath, err := store.SavePhoto(userID, albumID, photoID, bytes.NewReader(makeSamplePNGBytes(t, 200, 40, 40)))
	if err != nil {
		t.Fatal(err)
	}

	repo := &photoEditStubRepo{
		photos: map[uuid.UUID]*domain.Photo{
			photoID: {
				ID:       photoID,
				UserID:   userID,
				AlbumID:  &albumID,
				FilePath: srcPath,
				FileHash: "orig-hash",
				Metadata: map[string]interface{}{"title": "Portrait", "tags": []string{"studio"}},
				Status:   "completed",
			},
		},
	}
	h := &Handler{
		Storage:      store,
		PhotoService: service.NewPhotoService(repo, store, nil),
	}

	buildReq := func(mode string, imgBytes []byte) *http.Request {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		_ = mw.WriteField("mode", mode)
		fw, _ := mw.CreateFormFile("file", "edited.png")
		_, _ = fw.Write(imgBytes)
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/photos/"+photoID.String()+"/edited", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req = mux.SetURLVars(req, map[string]string{"id": photoID.String()})
		return req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	}

	// 1. Save edited copy -> 201 Created, new photo ID, preserves tags & sets "(Edited)" title
	copyRec := httptest.NewRecorder()
	h.SaveEditedPhotoHandler(copyRec, buildReq("copy", makeSamplePNGBytes(t, 30, 200, 80)))
	if copyRec.Code != http.StatusCreated {
		t.Fatalf("copy status = %d, want 201: %s", copyRec.Code, copyRec.Body.String())
	}
	var copyPhoto domain.Photo
	if err := json.Unmarshal(copyRec.Body.Bytes(), &copyPhoto); err != nil {
		t.Fatal(err)
	}
	if copyPhoto.ID == uuid.Nil || copyPhoto.ID == photoID {
		t.Fatalf("expected new photo ID for copy, got %s", copyPhoto.ID)
	}
	if copyPhoto.Metadata["title"] != "Portrait (Edited)" {
		t.Fatalf("expected title 'Portrait (Edited)', got %v", copyPhoto.Metadata["title"])
	}

	// 2. Overwrite original -> 200 OK, same ID, updated file hash & edited_at metadata
	overRec := httptest.NewRecorder()
	h.SaveEditedPhotoHandler(overRec, buildReq("overwrite", makeSamplePNGBytes(t, 40, 80, 240)))
	if overRec.Code != http.StatusOK {
		t.Fatalf("overwrite status = %d, want 200: %s", overRec.Code, overRec.Body.String())
	}
	var overPhoto domain.Photo
	if err := json.Unmarshal(overRec.Body.Bytes(), &overPhoto); err != nil {
		t.Fatal(err)
	}
	if overPhoto.ID != photoID {
		t.Fatalf("expected same photo ID %s on overwrite, got %s", photoID, overPhoto.ID)
	}
	if overPhoto.FileHash == "orig-hash" {
		t.Fatalf("expected updated file_hash after overwrite")
	}
	if _, ok := overPhoto.Metadata["edited_at"]; !ok {
		t.Fatalf("expected edited_at timestamp on overwritten photo")
	}
}
