package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"
)

// photoListStubRepo implements the one repository method the service under
// test needs. Embedding the full Repository interface satisfies its shape
// without a Postgres connection; no other method is called.
type photoListStubRepo struct {
	repository.Repository
	photos    []*domain.Photo
	err       error
	gotUserID uuid.UUID
}

func (s *photoListStubRepo) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	s.gotUserID = userID
	return s.photos, s.err
}

func TestPhotoNormalizePhotosEnsuresNonNilMetadataAndURL(t *testing.T) {
	first := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	second := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	photos := []*domain.Photo{
		{ID: first, Metadata: nil},
		{ID: second, Metadata: map[string]interface{}{"width": 640}},
	}

	got := normalizePhotos(photos)

	if len(got) != 2 {
		t.Fatalf("normalizePhotos returned %d photos, want 2", len(got))
	}
	for i, wantID := range []uuid.UUID{first, second} {
		if got[i] == nil || got[i].Metadata == nil {
			t.Fatalf("photo %d: Metadata is nil after normalization", i)
		}
		wantURL := "/api/v1/photos/" + wantID.String()
		if got[i].Metadata["url"] != wantURL {
			t.Errorf("photo %d: Metadata[url] = %v, want %q", i, got[i].Metadata["url"], wantURL)
		}
	}
	if got[1].Metadata["width"] != 640 {
		t.Errorf("existing metadata key lost: width = %v, want 640", got[1].Metadata["width"])
	}
}

func TestPhotoNormalizePhotosEmitsEmptyJSONArrayForNilInput(t *testing.T) {
	encoded, err := json.Marshal(normalizePhotos(nil))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(encoded) != "[]" {
		t.Errorf("normalized nil slice marshals to %s, want []", encoded)
	}
}

func TestPhotoListPhotosByUserIDEnrichesAndPropagatesErrors(t *testing.T) {
	userID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	photoID := uuid.MustParse("44444444-4444-4444-4444-444444444444")

	repo := &photoListStubRepo{photos: []*domain.Photo{{ID: photoID}}}
	svc := NewPhotoService(repo, nil, nil)

	photos, err := svc.ListPhotosByUserID(context.Background(), userID)
	if err != nil {
		t.Fatalf("ListPhotosByUserID returned error: %v", err)
	}
	if repo.gotUserID != userID {
		t.Errorf("repo received userID %s, want %s", repo.gotUserID, userID)
	}
	if len(photos) != 1 {
		t.Fatalf("got %d photos, want 1", len(photos))
	}
	if photos[0].Metadata == nil || photos[0].Metadata["url"] != "/api/v1/photos/"+photoID.String() {
		t.Errorf("photo was not enriched: metadata = %v", photos[0].Metadata)
	}

	repo.err = errors.New("database unavailable")
	if _, err := svc.ListPhotosByUserID(context.Background(), userID); err == nil {
		t.Fatal("expected repository error to be propagated")
	}
}

type photoEditStubRepo struct {
	repository.Repository
	photo   *domain.Photo
	updated *domain.Photo
}

func (s *photoEditStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	if s.photo == nil || s.photo.ID != id {
		return nil, errors.New("not found")
	}
	return s.photo, nil
}

func (s *photoEditStubRepo) UpdatePhotoMetadata(ctx context.Context, photo *domain.Photo) error {
	s.updated = photo
	return nil
}

func TestEditPhotoMetadataMergesMobileExifAndGPS(t *testing.T) {
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	photoID := uuid.MustParse("22222222-2222-2222-2222-222222222222")

	repo := &photoEditStubRepo{
		photo: &domain.Photo{
			ID:       photoID,
			UserID:   userID,
			Metadata: map[string]interface{}{"description": "Original note"},
		},
	}
	svc := NewPhotoService(repo, nil, nil)

	updated, err := svc.EditPhotoMetadata(context.Background(), photoID, userID, map[string]interface{}{
		"taken_at": "2026-12-13T14:14:28Z",
		"camera":   "SampleCam Pro",
		"make":     "SampleCam",
		"width":    float64(3072),
		"height":   float64(4096),
		"place":    "Sample District, Metro City",
		"gps": map[string]interface{}{
			"lat": 37.7749,
			"lng": -122.4194,
			"alt": 560.0,
		},
	})
	if err != nil {
		t.Fatalf("EditPhotoMetadata returned error: %v", err)
	}
	if repo.updated == nil {
		t.Fatal("expected UpdatePhotoMetadata to be called")
	}
	if updated.Metadata["description"] != "Original note" {
		t.Errorf("existing metadata wiped: %v", updated.Metadata["description"])
	}
	if updated.Metadata["camera"] != "SampleCam Pro" || updated.Metadata["make"] != "SampleCam" {
		t.Errorf("camera/make mismatch: %v / %v", updated.Metadata["camera"], updated.Metadata["make"])
	}
	if updated.Metadata["width"] != 3072 || updated.Metadata["height"] != 4096 {
		t.Errorf("width/height mismatch: %v x %v", updated.Metadata["width"], updated.Metadata["height"])
	}
	if updated.Metadata["taken_at"] != "2026-12-13T14:14:28Z" {
		t.Errorf("taken_at mismatch: %v", updated.Metadata["taken_at"])
	}
	loc, ok := updated.Metadata["location"].(map[string]interface{})
	if !ok || loc["lat"] != 37.7749 || loc["lng"] != -122.4194 || loc["address"] != "Sample District, Metro City" {
		t.Errorf("location mismatch: %v", updated.Metadata["location"])
	}

	// Zeroed (0,0) GPS updates must be ignored rather than creating bogus Null Island pins.
	_, err = svc.EditPhotoMetadata(context.Background(), photoID, userID, map[string]interface{}{
		"gps": map[string]interface{}{"lat": float64(0), "lng": float64(0)},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	locAfter, _ := repo.updated.Metadata["location"].(map[string]interface{})
	if locAfter["lat"] != 37.7749 {
		t.Errorf("zero GPS overwrote valid coordinates: %v", locAfter)
	}
}

type concurrentUploadStubRepo struct {
	repository.Repository
	mu       sync.Mutex
	album    *domain.Album
	byHash   map[string]*domain.Photo
	sessions map[uuid.UUID]*domain.UploadSession
}

func (r *concurrentUploadStubRepo) GetAlbumByID(ctx context.Context, id uuid.UUID) (*domain.Album, error) {
	return r.album, nil
}

func (r *concurrentUploadStubRepo) FindPhotoByHash(ctx context.Context, userID uuid.UUID, hash string) (*domain.Photo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.byHash[userID.String()+":"+hash]; ok {
		return p, nil
	}
	return nil, errors.New("not found")
}

func (r *concurrentUploadStubRepo) CreatePhoto(ctx context.Context, photo *domain.Photo) error {
	// Simulate slight DB write latency so concurrent callers would race without hash locking.
	time.Sleep(25 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byHash[photo.UserID.String()+":"+photo.FileHash] = photo
	return nil
}

func TestUploadPhotoConcurrentDeduplicatesCleanly(t *testing.T) {
	baseDir := t.TempDir()
	cacheDir := t.TempDir()
	fsMgr, err := storage.NewFileSystemManager(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	fsMgr.CachePath = cacheDir

	userID := uuid.New()
	albumID := uuid.New()
	repo := &concurrentUploadStubRepo{
		album:  &domain.Album{ID: albumID, UserID: userID, Title: "Camera Roll"},
		byHash: make(map[string]*domain.Photo),
	}
	svc := NewPhotoService(repo, fsMgr, nil)

	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()

	var wg sync.WaitGroup
	errs := make([]error, 2)
	photos := make([]*domain.Photo, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			photos[idx], errs[idx] = svc.UploadPhoto(context.Background(), userID, albumID, bytes.NewReader(raw), "image/jpeg", "IMG_TEST.jpg")
		}(i)
	}
	wg.Wait()

	createdCnt, dupCnt := 0, 0
	for _, e := range errs {
		if e == nil {
			createdCnt++
		} else if errors.Is(e, ErrDuplicatePhoto) {
			dupCnt++
		} else {
			t.Fatalf("unexpected upload error: %v", e)
		}
	}
	if createdCnt != 1 || dupCnt != 1 {
		t.Fatalf("got created=%d dup=%d, want 1 and 1 (errs=%v)", createdCnt, dupCnt, errs)
	}

	entries, err := os.ReadDir(filepath.Join(baseDir, "Camera Roll"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "IMG_TEST.jpg" {
		t.Fatalf("expected single clean IMG_TEST.jpg in Camera Roll, got %v", entries)
	}
}

func (r *concurrentUploadStubRepo) CreateUploadSession(ctx context.Context, sess *domain.UploadSession) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessions == nil {
		r.sessions = map[uuid.UUID]*domain.UploadSession{}
	}
	copySess := *sess
	r.sessions[sess.ID] = &copySess
	return nil
}

func (r *concurrentUploadStubRepo) GetUploadSession(ctx context.Context, id, userID uuid.UUID) (*domain.UploadSession, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sessions != nil {
		if s, ok := r.sessions[id]; ok && s.UserID == userID {
			copySess := *s
			return &copySess, nil
		}
	}
	return nil, errors.New("not found")
}

func (r *concurrentUploadStubRepo) UpdateUploadSessionProgress(ctx context.Context, id, userID uuid.UUID, uploadedBytes int64, status string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.sessions[id]; ok && s.UserID == userID {
		s.UploadedBytes = uploadedBytes
		s.Status = status
		return nil
	}
	return errors.New("not found")
}

func (r *concurrentUploadStubRepo) DeleteUploadSession(ctx context.Context, id, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.sessions, id)
	return nil
}

func TestPhotoService_ChunkedVideoUploadSession(t *testing.T) {
	baseDir := t.TempDir()
	cacheDir := t.TempDir()
	fsMgr, err := storage.NewFileSystemManager(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	fsMgr.CachePath = cacheDir

	userID := uuid.New()
	albumID := uuid.New()
	repo := &concurrentUploadStubRepo{
		album:  &domain.Album{ID: albumID, UserID: userID, Title: "Camera Roll"},
		byHash: map[string]*domain.Photo{},
	}
	svc := NewPhotoService(repo, fsMgr, nil)

	// Valid ISO Base Media (MP4) header: [size][ftyp][mp42]
	mp4Bytes := []byte{0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2', 0x00, 0x00, 0x00, 0x00, 'm', 'p', '4', '2', 'i', 's', 'o', 'm', 'd', 'a', 't', 'a'}
	sess, existing, err := svc.CreateUploadSession(context.Background(), userID, albumID, "holiday_4k.mp4", "video/mp4", int64(len(mp4Bytes)), "")
	if err != nil || existing != nil {
		t.Fatalf("CreateUploadSession failed: sess=%v existing=%v err=%v", sess, existing, err)
	}

	// Upload first half
	if _, err := svc.AppendUploadChunk(context.Background(), userID, sess.ID, 0, bytes.NewReader(mp4Bytes[:14]), 100<<20); err != nil {
		t.Fatalf("chunk 1 failed: %v", err)
	}
	// Wrong offset must fail cleanly with ErrChunkOffsetMismatch and server's true offset
	if cur, err := svc.AppendUploadChunk(context.Background(), userID, sess.ID, 99, bytes.NewReader([]byte{1}), 100<<20); !errors.Is(err, ErrChunkOffsetMismatch) || cur.UploadedBytes != 14 {
		t.Fatalf("expected offset mismatch at 14, got cur=%+v err=%v", cur, err)
	}
	// Upload second half
	if _, err := svc.AppendUploadChunk(context.Background(), userID, sess.ID, 14, bytes.NewReader(mp4Bytes[14:]), 100<<20); err != nil {
		t.Fatalf("chunk 2 failed: %v", err)
	}

	photo, err := svc.CompleteUploadSession(context.Background(), userID, sess.ID)
	if err != nil {
		t.Fatalf("CompleteUploadSession failed: %v", err)
	}
	if photo.Metadata["content_type"] != "video/mp4" || photo.Metadata["media_type"] != "video" {
		t.Fatalf("unexpected video metadata: %+v", photo.Metadata)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "Camera Roll", "holiday_4k.mp4")); err != nil {
		t.Fatalf("expected saved video file in Camera Roll: %v", err)
	}
}
