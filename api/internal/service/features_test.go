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

type featuresStubRepo struct {
	repository.Repository
	photos      map[uuid.UUID]*domain.Photo
	albums      map[uuid.UUID]*domain.Album
	shares      map[string]*domain.AlbumShare
	softDeleted []uuid.UUID
	hardDeleted []uuid.UUID
	movedAlbum  uuid.UUID
}

func newFeaturesStubRepo() *featuresStubRepo {
	return &featuresStubRepo{
		photos: make(map[uuid.UUID]*domain.Photo),
		albums: make(map[uuid.UUID]*domain.Album),
		shares: make(map[string]*domain.AlbumShare),
	}
}

func (r *featuresStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	p, ok := r.photos[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return p, nil
}

func (r *featuresStubRepo) SetPhotoFavorite(ctx context.Context, id, userID uuid.UUID, favorite bool) error {
	p, ok := r.photos[id]
	if !ok || p.UserID != userID {
		return errors.New("not found")
	}
	p.IsFavorite = favorite
	return nil
}

func (r *featuresStubRepo) SoftDeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	p, ok := r.photos[id]
	if !ok || p.UserID != userID {
		return errors.New("not found")
	}
	now := time.Now()
	p.DeletedAt = &now
	r.softDeleted = append(r.softDeleted, id)
	return nil
}

func (r *featuresStubRepo) DeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	p, ok := r.photos[id]
	if !ok || p.UserID != userID {
		return errors.New("not found")
	}
	delete(r.photos, id)
	r.hardDeleted = append(r.hardDeleted, id)
	return nil
}

func (r *featuresStubRepo) GetAlbumByID(ctx context.Context, id uuid.UUID) (*domain.Album, error) {
	a, ok := r.albums[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return a, nil
}

func (r *featuresStubRepo) MovePhotosToAlbum(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, albumID uuid.UUID) error {
	r.movedAlbum = albumID
	for _, id := range photoIDs {
		if p, ok := r.photos[id]; ok && p.UserID == userID {
			aid := albumID
			p.AlbumID = &aid
		}
	}
	return nil
}

func (r *featuresStubRepo) ListAlbumShares(ctx context.Context, albumID, userID uuid.UUID) ([]*domain.AlbumShare, error) {
	return nil, nil
}

func (r *featuresStubRepo) CreateAlbumShare(ctx context.Context, share *domain.AlbumShare) error {
	r.shares[share.Token] = share
	return nil
}

func (r *featuresStubRepo) GetAlbumShareByToken(ctx context.Context, token string) (*domain.AlbumShare, error) {
	s, ok := r.shares[token]
	if !ok {
		return nil, errors.New("not found")
	}
	return s, nil
}

func (r *featuresStubRepo) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	var out []*domain.Photo
	for _, p := range r.photos {
		if p.AlbumID != nil && *p.AlbumID == albumID && p.DeletedAt == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func TestClusterFacesByEmbedding(t *testing.T) {
	f1 := &domain.DetectedFace{ID: uuid.New(), Embedding: []float64{1, 0, 0}}
	f2 := &domain.DetectedFace{ID: uuid.New(), Embedding: []float64{0.98, 0.05, 0}}
	f3 := &domain.DetectedFace{ID: uuid.New(), Embedding: []float64{0, 1, 0}}

	clusters := clusterFacesByEmbedding([]*domain.DetectedFace{f1, f2, f3}, maxDistance)
	if len(clusters) != 2 {
		t.Fatalf("got %d clusters, want 2", len(clusters))
	}
	if clusters[0].Count != 2 || clusters[1].Count != 1 {
		t.Errorf("unexpected cluster counts: %d, %d", clusters[0].Count, clusters[1].Count)
	}
}

func TestPhotoServiceFavoriteDeleteBatchAndAlbumShare(t *testing.T) {
	userID := uuid.New()
	albumID := uuid.New()
	targetAlbumID := uuid.New()
	photoID := uuid.New()

	repo := newFeaturesStubRepo()
	repo.albums[albumID] = &domain.Album{ID: albumID, UserID: userID, Title: "Trip"}
	repo.albums[targetAlbumID] = &domain.Album{ID: targetAlbumID, UserID: userID, Title: "Archive"}
	repo.photos[photoID] = &domain.Photo{ID: photoID, UserID: userID, AlbumID: &albumID}

	photoSvc := NewPhotoService(repo, nil, nil)
	albumSvc := NewAlbumService(repo)

	fav, err := photoSvc.ToggleFavorite(context.Background(), photoID, userID)
	if err != nil || !fav {
		t.Fatalf("ToggleFavorite = (%v, %v), want (true, nil)", fav, err)
	}

	moved, err := photoSvc.BatchAction(context.Background(), userID, "move", []uuid.UUID{photoID}, &targetAlbumID)
	if err != nil || moved != 1 {
		t.Fatalf("BatchAction move = (%d, %v), want (1, nil)", moved, err)
	}
	if repo.movedAlbum != targetAlbumID {
		t.Errorf("movedAlbum = %s, want %s", repo.movedAlbum, targetAlbumID)
	}

	share, err := albumSvc.CreateShare(context.Background(), targetAlbumID, userID)
	if err != nil || share.Token == "" {
		t.Fatalf("CreateShare failed: %v", err)
	}
	alb, photos, err := albumSvc.GetSharedAlbum(context.Background(), share.Token)
	if err != nil || alb.ID != targetAlbumID || len(photos) != 1 {
		t.Fatalf("GetSharedAlbum = (%v, %d, %v)", alb, len(photos), err)
	}

	// Soft-delete first, then hard-delete when already in trash.
	if err := photoSvc.DeletePhoto(context.Background(), photoID, userID); err != nil {
		t.Fatalf("soft DeletePhoto: %v", err)
	}
	if len(repo.softDeleted) != 1 || len(repo.hardDeleted) != 0 {
		t.Fatalf("expected soft delete only, got soft=%d hard=%d", len(repo.softDeleted), len(repo.hardDeleted))
	}
	if err := photoSvc.DeletePhoto(context.Background(), photoID, userID); err != nil {
		t.Fatalf("permanent DeletePhoto: %v", err)
	}
	if len(repo.hardDeleted) != 1 {
		t.Fatalf("expected permanent delete on second call")
	}
}

type faceMatchStubRepo struct {
	repository.Repository
	people      map[uuid.UUID]*domain.Person
	photos      map[uuid.UUID]*domain.Photo
	personFaces []*domain.PersonFace
	detected    map[uuid.UUID]*domain.DetectedFace
	tags        []*domain.PhotoTag
}

func (r *faceMatchStubRepo) GetPerson(ctx context.Context, id, userID uuid.UUID) (*domain.Person, error) {
	p, ok := r.people[id]
	if !ok || p.UserID != userID {
		return nil, errors.New("person not found")
	}
	return p, nil
}

func (r *faceMatchStubRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	p, ok := r.photos[id]
	if !ok {
		return nil, errors.New("photo not found")
	}
	return p, nil
}

func (r *faceMatchStubRepo) GetDetectedFace(ctx context.Context, id, userID uuid.UUID) (*domain.DetectedFace, error) {
	df, ok := r.detected[id]
	if !ok || df.UserID != userID {
		return nil, errors.New("face not found")
	}
	return df, nil
}

func (r *faceMatchStubRepo) ListPersonFaces(ctx context.Context, userID uuid.UUID) ([]*domain.PersonFace, error) {
	var out []*domain.PersonFace
	for _, pf := range r.personFaces {
		if pf.UserID == userID {
			out = append(out, pf)
		}
	}
	return out, nil
}

func (r *faceMatchStubRepo) AddPersonFace(ctx context.Context, pf *domain.PersonFace) error {
	r.personFaces = append(r.personFaces, pf)
	return nil
}

func (r *faceMatchStubRepo) ListUnidentifiedDetectedFaces(ctx context.Context, userID uuid.UUID) ([]*domain.DetectedFace, error) {
	var out []*domain.DetectedFace
	for _, df := range r.detected {
		if df.UserID == userID && df.PersonID == nil {
			out = append(out, df)
		}
	}
	return out, nil
}

func (r *faceMatchStubRepo) SetDetectedFaceMatch(ctx context.Context, id, personID uuid.UUID) error {
	df, ok := r.detected[id]
	if !ok {
		return errors.New("face not found")
	}
	pid := personID
	df.PersonID = &pid
	return nil
}

func (r *faceMatchStubRepo) ListTagsByPhoto(ctx context.Context, photoID uuid.UUID) ([]*domain.PhotoTag, error) {
	var out []*domain.PhotoTag
	for _, t := range r.tags {
		if t.PhotoID == photoID {
			out = append(out, t)
		}
	}
	return out, nil
}

func (r *faceMatchStubRepo) CreatePhotoTag(ctx context.Context, tag *domain.PhotoTag) error {
	r.tags = append(r.tags, tag)
	return nil
}

func TestFaceService_AssignClusterAutoMatchesLibrary(t *testing.T) {
	userID := uuid.New()
	aliceID := uuid.New()
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()
	f1, f2, f3 := uuid.New(), uuid.New(), uuid.New()

	repo := &faceMatchStubRepo{
		people: map[uuid.UUID]*domain.Person{
			aliceID: {ID: aliceID, UserID: userID, Name: "Alice"},
		},
		photos: map[uuid.UUID]*domain.Photo{
			p1: {ID: p1, UserID: userID},
			p2: {ID: p2, UserID: userID},
			p3: {ID: p3, UserID: userID},
		},
		detected: map[uuid.UUID]*domain.DetectedFace{
			f1: {ID: f1, PhotoID: p1, UserID: userID, X: 0.1, Y: 0.1, W: 0.2, H: 0.2, Embedding: []float64{1, 0, 0}},
			f2: {ID: f2, PhotoID: p2, UserID: userID, X: 0.2, Y: 0.2, W: 0.2, H: 0.2, Embedding: []float64{0.99, 0.05, 0}},
			f3: {ID: f3, PhotoID: p3, UserID: userID, X: 0.3, Y: 0.3, W: 0.2, H: 0.2, Embedding: []float64{0, 1, 0}},
		},
	}

	tagSvc := NewPhotoTagService(nil, repo)
	faceSvc := NewFaceService(repo, nil, nil, tagSvc)

	// Assigning f1 in a cluster should also auto-match f2 (same person) and leave f3 unidentified.
	assigned, autoMatched, err := faceSvc.AssignCluster(context.Background(), userID, []uuid.UUID{f1}, aliceID)
	if err != nil {
		t.Fatalf("AssignCluster failed: %v", err)
	}
	if assigned != 1 || autoMatched != 1 {
		t.Fatalf("AssignCluster = (assigned=%d, autoMatched=%d), want (1, 1)", assigned, autoMatched)
	}
	if repo.detected[f2].PersonID == nil || *repo.detected[f2].PersonID != aliceID {
		t.Fatalf("expected f2 to be auto-matched to Alice")
	}
	if repo.detected[f3].PersonID != nil {
		t.Fatalf("expected f3 (different face) to stay unidentified")
	}
	if len(repo.tags) != 2 {
		t.Fatalf("expected 2 photo tags created, got %d", len(repo.tags))
	}
}
