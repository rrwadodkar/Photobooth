package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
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
