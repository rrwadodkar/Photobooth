package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/ai"
	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/service"
	"photobooth-api/pkg/storage"
)

type securityStubRepo struct {
	repository.Repository
	photo   *domain.Photo
	trashed []*domain.Photo
	deleted []uuid.UUID
}

func (r *securityStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	if r.photo != nil && r.photo.ID == id {
		return r.photo, nil
	}
	for _, p := range r.trashed {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, errors.New("not found")
}

func (r *securityStubRepo) UpdatePhotoMetadata(ctx context.Context, photo *domain.Photo) error {
	r.photo = photo
	return nil
}

func (r *securityStubRepo) ListTrashedPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	return r.trashed, nil
}

func (r *securityStubRepo) DeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	r.deleted = append(r.deleted, id)
	return nil
}

func TestRateLimiterAndMiddleware(t *testing.T) {
	rl := NewRateLimiter(2, time.Minute)
	if !rl.Allow("1.2.3.4") || !rl.Allow("1.2.3.4") {
		t.Fatal("first 2 requests should be allowed")
	}
	if rl.Allow("1.2.3.4") {
		t.Fatal("3rd request should be rate-limited")
	}
	if !rl.Allow("5.6.7.8") {
		t.Fatal("different IP should have its own bucket")
	}
}

func TestMediaScopedJWTRejectedOnAPIAndAcceptedOnMedia(t *testing.T) {
	userID := uuid.New()
	mediaTok, err := service.JWTGenerateMediaToken(userID)
	if err != nil {
		t.Fatalf("JWTGenerateMediaToken: %v", err)
	}

	h := &Handler{}
	apiMW := JWTAuthMiddleware(h)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/albums", nil)
	req.Header.Set("Authorization", "Bearer "+mediaTok)
	rec := httptest.NewRecorder()
	apiMW.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for media token on API route, got %d", rec.Code)
	}

	photoReq := httptest.NewRequest(http.MethodGet, "/api/v1/photos/123?token="+mediaTok, nil)
	gotUser, err := authenticatePhotoRequest(h, photoReq)
	if err != nil || gotUser != userID {
		t.Fatalf("authenticatePhotoRequest = (%s, %v), want %s", gotUser, err, userID)
	}
}

func TestHealthReadyEditMetadataEmptyTrashAndPagination(t *testing.T) {
	userID := uuid.New()
	photoID := uuid.New()
	trashedID := uuid.New()
	now := time.Now()

	repo := &securityStubRepo{
		photo: &domain.Photo{ID: photoID, UserID: userID, Metadata: map[string]interface{}{}},
		trashed: []*domain.Photo{
			{ID: trashedID, UserID: userID, DeletedAt: &now, Metadata: map[string]interface{}{}},
		},
	}
	h := &Handler{
		PhotoService: service.NewPhotoService(repo, nil, nil),
		ReadyCheck:   func(ctx context.Context) error { return nil },
	}

	// Healthz
	hrec := httptest.NewRecorder()
	h.HealthzHandler(hrec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if hrec.Code != http.StatusOK {
		t.Fatalf("healthz status = %d", hrec.Code)
	}

	// Readyz OK and Error
	rrec := httptest.NewRecorder()
	h.ReadyzHandler(rrec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rrec.Code != http.StatusOK {
		t.Fatalf("readyz status = %d", rrec.Code)
	}
	h.ReadyCheck = func(ctx context.Context) error { return errors.New("db down") }
	rrec2 := httptest.NewRecorder()
	h.ReadyzHandler(rrec2, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rrec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz failing status = %d, want 503", rrec2.Code)
	}

	// Edit photo metadata
	ereq := httptest.NewRequest(http.MethodPatch, "/api/v1/photos/"+photoID.String(), bytes.NewBufferString(`{"title":"Sunset","place":"Goa"}`))
	ereq = mux.SetURLVars(ereq, map[string]string{"id": photoID.String()})
	ereq = ereq.WithContext(context.WithValue(ereq.Context(), userIDContextKey, userID))
	erec := httptest.NewRecorder()
	h.EditPhotoMetadataHandler(erec, ereq)
	if erec.Code != http.StatusOK {
		t.Fatalf("edit metadata status = %d (%s)", erec.Code, erec.Body.String())
	}
	var updated domain.Photo
	_ = json.Unmarshal(erec.Body.Bytes(), &updated)
	if updated.Metadata["title"] != "Sunset" || updated.Metadata["place"] != "Goa" {
		t.Errorf("unexpected updated metadata: %+v", updated.Metadata)
	}

	// Empty trash
	treq := httptest.NewRequest(http.MethodDelete, "/api/v1/photos/trash", nil)
	treq = treq.WithContext(context.WithValue(treq.Context(), userIDContextKey, userID))
	trec := httptest.NewRecorder()
	h.EmptyTrashHandler(trec, treq)
	if trec.Code != http.StatusOK || len(repo.deleted) != 1 {
		t.Fatalf("empty trash status=%d deleted=%d", trec.Code, len(repo.deleted))
	}

	// Pagination helper
	items := []*domain.Photo{{ID: uuid.New()}, {ID: uuid.New()}, {ID: uuid.New()}}
	page := paginatePhotos(items, httptest.NewRequest(http.MethodGet, "/api/v1/photos?offset=1&limit=1", nil))
	if len(page) != 1 || page[0].ID != items[1].ID {
		t.Fatalf("unexpected page result: %+v", page)
	}
}

type albumOwnerStubRepo struct {
	repository.Repository
	album *domain.Album
}

func (r *albumOwnerStubRepo) GetAlbumByID(ctx context.Context, id uuid.UUID) (*domain.Album, error) {
	if r.album != nil && r.album.ID == id {
		return r.album, nil
	}
	return nil, errors.New("not found")
}

func (r *albumOwnerStubRepo) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
	if r.album != nil && r.album.UserID == userID {
		return []*domain.Album{r.album}, nil
	}
	return []*domain.Album{}, nil
}

func (r *albumOwnerStubRepo) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	return []*domain.Photo{{ID: uuid.New(), AlbumID: &albumID}}, nil
}

func TestSecurityHardeningControls(t *testing.T) {
	ownerID := uuid.New()
	attackerID := uuid.New()
	albumID := uuid.New()
	repo := &albumOwnerStubRepo{album: &domain.Album{ID: albumID, UserID: ownerID, Title: "Private"}}
	store, err := storage.NewFileSystemManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{
		AlbumService: service.NewAlbumService(repo),
		PhotoService: service.NewPhotoService(repo, store, nil),
		Storage:      store,
	}

	// 1. IDOR: attacker cannot list photos in owner's album
	lreq := httptest.NewRequest(http.MethodGet, "/api/v1/albums/"+albumID.String()+"/photos", nil)
	lreq = mux.SetURLVars(lreq, map[string]string{"id": albumID.String()})
	lreq = lreq.WithContext(context.WithValue(lreq.Context(), userIDContextKey, attackerID))
	lrec := httptest.NewRecorder()
	h.ListPhotosHandler(lrec, lreq)
	if lrec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-user ListPhotosHandler, got %d", lrec.Code)
	}

	// 2. Stored XSS prevention: HTML/SVG payload upload rejected (415)
	var upBody bytes.Buffer
	mw := multipart.NewWriter(&upBody)
	fw, _ := mw.CreateFormFile("file", "xss.html")
	_, _ = fw.Write([]byte("<html><script>alert(1)</script></html>"))
	_ = mw.Close()
	ureq := httptest.NewRequest(http.MethodPost, "/api/v1/albums/"+albumID.String()+"/photos", &upBody)
	ureq.Header.Set("Content-Type", mw.FormDataContentType())
	ureq = mux.SetURLVars(ureq, map[string]string{"id": albumID.String()})
	ureq = ureq.WithContext(context.WithValue(ureq.Context(), userIDContextKey, ownerID))
	urec := httptest.NewRecorder()
	h.UploadPhotoHandler(urec, ureq)
	if urec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for HTML upload, got %d (%s)", urec.Code, urec.Body.String())
	}

	// 3. Query-string JWT rejects full-access session token (must be media-scoped)
	sessionTok, _ := service.JWTGenerateToken(ownerID)
	qreq := httptest.NewRequest(http.MethodGet, "/api/v1/photos/123?token="+sessionTok, nil)
	if _, err := authenticatePhotoRequest(h, qreq); err == nil {
		t.Fatal("expected query-string session token to be rejected")
	}

	// 4. CORS allowlist blocks untrusted Origin and allows localhost:3000
	corsH := SecurityAndCORSMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	evilReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	evilReq.Header.Set("Origin", "https://evil.example")
	evilRec := httptest.NewRecorder()
	corsH.ServeHTTP(evilRec, evilReq)
	if got := evilRec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty ACAO for evil.example, got %q", got)
	}
	goodReq := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	goodReq.Header.Set("Origin", "http://localhost:3000")
	goodRec := httptest.NewRecorder()
	corsH.ServeHTTP(goodRec, goodReq)
	if got := goodRec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("expected http://localhost:3000 ACAO, got %q", got)
	}

	// 5. Rate limiter ignores spoofed XFF from external IP
	spoofReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	spoofReq.RemoteAddr = "203.0.113.5:12345"
	spoofReq.Header.Set("X-Forwarded-For", "198.51.100.99")
	if got := clientIP(spoofReq); got != "203.0.113.5" {
		t.Fatalf("expected RemoteAddr IP 203.0.113.5, got %q", got)
	}

	// 6. SSRF checks block metadata & internal services while allowing Ollama
	for _, blocked := range []string{
		"http://169.254.169.254/latest/meta-data",
		"http://vault:8200/v1/secret",
		"http://user:pass@localhost:11434",
		"file:///etc/passwd",
	} {
		if err := ai.ValidateInferenceURL(blocked); err == nil {
			t.Fatalf("expected ValidateInferenceURL to block %q", blocked)
		}
	}
	if err := ai.ValidateInferenceURL("http://host.docker.internal:11434"); err != nil {
		t.Fatalf("expected Ollama URL allowed, got %v", err)
	}

	// 7. Encrypted AI API keys round-trip via AES-GCM
	enc := service.EncryptSettingSecret("sk-test-secret-key")
	if enc == "sk-test-secret-key" || len(enc) < 10 {
		t.Fatalf("expected encrypted secret, got %q", enc)
	}
	if dec := service.DecryptSettingSecret(enc); dec != "sk-test-secret-key" {
		t.Fatalf("decrypted = %q, want sk-test-secret-key", dec)
	}
}
