package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

type enricherStubRepo struct {
	repository.Repository
	userID        uuid.UUID
	person        *domain.Person
	photos        map[uuid.UUID]*domain.Photo
	personFaces   []*domain.PersonFace
	detectedFaces []*domain.DetectedFace
	photoTags     []*domain.PhotoTag
	faceScanned   map[uuid.UUID]bool
}

func (r *enricherStubRepo) ListUsersWithFaceMatchBacklog(ctx context.Context) ([]uuid.UUID, error) {
	hasRef := len(r.personFaces) > 0
	if !hasRef {
		return nil, nil
	}
	for _, df := range r.detectedFaces {
		if df.PersonID == nil {
			return []uuid.UUID{r.userID}, nil
		}
	}
	return nil, nil
}

func (r *enricherStubRepo) ListPersonFaces(ctx context.Context, userID uuid.UUID) ([]*domain.PersonFace, error) {
	return r.personFaces, nil
}

func (r *enricherStubRepo) ListUnidentifiedDetectedFaces(ctx context.Context, userID uuid.UUID) ([]*domain.DetectedFace, error) {
	var out []*domain.DetectedFace
	for _, df := range r.detectedFaces {
		if df.PersonID == nil {
			out = append(out, df)
		}
	}
	return out, nil
}

func (r *enricherStubRepo) SetDetectedFaceMatch(ctx context.Context, id uuid.UUID, personID uuid.UUID) error {
	for _, df := range r.detectedFaces {
		if df.ID == id {
			pid := personID
			df.PersonID = &pid
		}
	}
	return nil
}

func (r *enricherStubRepo) ListTagsByPhoto(ctx context.Context, photoID uuid.UUID) ([]*domain.PhotoTag, error) {
	var out []*domain.PhotoTag
	for _, t := range r.photoTags {
		if t.PhotoID == photoID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (r *enricherStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	if ph, ok := r.photos[id]; ok {
		return ph, nil
	}
	return nil, errors.New("not found")
}

func (r *enricherStubRepo) GetPerson(ctx context.Context, id, userID uuid.UUID) (*domain.Person, error) {
	if r.person != nil && r.person.ID == id && r.person.UserID == userID {
		return r.person, nil
	}
	return nil, errors.New("not found")
}

func (r *enricherStubRepo) CreatePhotoTag(ctx context.Context, tag *domain.PhotoTag) error {
	r.photoTags = append(r.photoTags, tag)
	return nil
}

func (r *enricherStubRepo) ListPhotosNeedingFaceScan(ctx context.Context, limit int) ([]*domain.Photo, error) {
	return nil, nil
}

func (r *enricherStubRepo) ListPhotosNeedingMetadataBatch(ctx context.Context, limit int) ([]*domain.Photo, error) {
	return nil, nil
}

func (r *enricherStubRepo) MarkPhotoFaceScanned(ctx context.Context, photoID uuid.UUID) error {
	if r.faceScanned == nil {
		r.faceScanned = map[uuid.UUID]bool{}
	}
	r.faceScanned[photoID] = true
	return nil
}

func (r *enricherStubRepo) ListPhotosWithAITags(ctx context.Context) ([]*domain.Photo, error) {
	return nil, nil
}

func TestBackgroundEnricher_AutoMapsUnidentifiedFaces(t *testing.T) {
	userID := uuid.New()
	personID := uuid.New()
	photoID := uuid.New()
	faceID := uuid.New()

	repo := &enricherStubRepo{
		userID: userID,
		person: &domain.Person{ID: personID, UserID: userID, Name: "Maya"},
		photos: map[uuid.UUID]*domain.Photo{
			photoID: {ID: photoID, UserID: userID, FilePath: "/library/sample.jpg"},
		},
		personFaces: []*domain.PersonFace{
			{ID: uuid.New(), UserID: userID, PersonID: personID, Embedding: []float64{1, 0, 0}},
		},
		detectedFaces: []*domain.DetectedFace{
			{ID: faceID, PhotoID: photoID, UserID: userID, X: 0.2, Y: 0.2, W: 0.3, H: 0.3, Embedding: []float64{0.98, 0.02, 0}},
		},
	}

	tagSvc := NewPhotoTagService(nil, repo, nil)
	faceSvc := NewFaceService(repo, nil, nil, tagSvc)
	enricher := NewBackgroundEnricher(repo, faceSvc, tagSvc, EnricherConfig{WarmupDelay: -1})

	matched := enricher.processMatchPass(context.Background())
	if matched != 1 {
		t.Fatalf("matched = %d, want 1", matched)
	}
	if repo.detectedFaces[0].PersonID == nil || *repo.detectedFaces[0].PersonID != personID {
		t.Fatalf("expected detected face matched to %s, got %+v", personID, repo.detectedFaces[0].PersonID)
	}
	if len(repo.photoTags) != 1 || repo.photoTags[0].PersonID != personID {
		t.Fatalf("expected photo tag created for %s, got %+v", personID, repo.photoTags)
	}

	// Verify Run stops cleanly on context cancellation.
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() {
		enricher.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatal("BackgroundEnricher.Run did not exit on ctx cancellation")
	}
}
