package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

type memoryStubRepo struct {
	repository.Repository
	photos  []*domain.Photo
	albums  []*domain.Album
	people  []*domain.Person
	byPers  map[uuid.UUID][]*domain.Photo
	videos  map[uuid.UUID]*domain.MemoryVideo
	deleted []uuid.UUID
}

func (r *memoryStubRepo) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	return r.photos, nil
}

func (r *memoryStubRepo) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
	return r.albums, nil
}

func (r *memoryStubRepo) ListPeople(ctx context.Context, userID uuid.UUID) ([]*domain.Person, error) {
	return r.people, nil
}

func (r *memoryStubRepo) ListPhotosByPerson(ctx context.Context, personID, userID uuid.UUID) ([]*domain.Photo, error) {
	return r.byPers[personID], nil
}

func (r *memoryStubRepo) ListMemoryVideosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.MemoryVideo, error) {
	out := make([]*domain.MemoryVideo, 0, len(r.videos))
	for _, v := range r.videos {
		out = append(out, v)
	}
	return out, nil
}

func (r *memoryStubRepo) GetMemoryVideoByID(ctx context.Context, id, userID uuid.UUID) (*domain.MemoryVideo, error) {
	return r.videos[id], nil
}

func (r *memoryStubRepo) DeleteMemoryVideo(ctx context.Context, id, userID uuid.UUID) error {
	delete(r.videos, id)
	r.deleted = append(r.deleted, id)
	return nil
}

func TestMemoryService_SuggestListAndDelete(t *testing.T) {
	userID := uuid.New()
	albumID := uuid.New()
	personID := uuid.New()
	now := time.Now()

	p1 := &domain.Photo{
		ID:         uuid.New(),
		UserID:     userID,
		AlbumID:    &albumID,
		IsFavorite: true,
		Metadata:   map[string]interface{}{"place": "Goa"},
		CreatedAt:  now,
	}
	p2 := &domain.Photo{
		ID:         uuid.New(),
		UserID:     userID,
		AlbumID:    &albumID,
		IsFavorite: true,
		Metadata:   map[string]interface{}{"place": "Goa"},
		CreatedAt:  now.Add(-time.Hour),
	}
	vidID := uuid.New()
	repo := &memoryStubRepo{
		photos: []*domain.Photo{p1, p2},
		albums: []*domain.Album{{ID: albumID, UserID: userID, Title: "Beach Trip"}},
		people: []*domain.Person{{ID: personID, UserID: userID, Name: "Alice"}},
		byPers: map[uuid.UUID][]*domain.Photo{personID: {p1, p2}},
		videos: map[uuid.UUID]*domain.MemoryVideo{
			vidID: {ID: vidID, UserID: userID, Title: "Goa", Status: "completed"},
		},
	}

	svc := NewMemoryService(repo, nil, nil)
	sugs, err := svc.SuggestMemories(context.Background(), userID)
	if err != nil {
		t.Fatalf("SuggestMemories: %v", err)
	}
	// Expect Favorites, Recent, Place (Goa), Album (Beach Trip), Person (Alice)
	if len(sugs) != 5 {
		t.Fatalf("got %d suggestions, want 5 (%+v)", len(sugs), sugs)
	}

	list, err := svc.ListMemories(context.Background(), userID)
	if err != nil || len(list) != 1 || list[0].VideoURL == "" {
		t.Fatalf("ListMemories = (%+v, %v)", list, err)
	}

	if err := svc.DeleteMemory(context.Background(), vidID, userID); err != nil || len(repo.deleted) != 1 {
		t.Fatalf("DeleteMemory failed: %v", err)
	}
}

func TestMemoryService_PromptAndTagResolution(t *testing.T) {
	userID := uuid.New()
	albumID := uuid.New()
	personID := uuid.New()
	now := time.Now()

	pBeach := &domain.Photo{
		ID:        uuid.New(),
		UserID:    userID,
		AlbumID:   &albumID,
		Metadata:  map[string]interface{}{"tags": []interface{}{"beach", "sunset"}, "place": "Goa"},
		CreatedAt: now,
	}
	pIndoor := &domain.Photo{
		ID:        uuid.New(),
		UserID:    userID,
		Metadata:  map[string]interface{}{"tags": []interface{}{"indoor", "celebration"}, "description": "Family dinner"},
		CreatedAt: now.Add(-time.Hour),
	}
	repo := &memoryStubRepo{
		photos: []*domain.Photo{pBeach, pIndoor},
		albums: []*domain.Album{{ID: albumID, UserID: userID, Title: "Summer Trip"}},
		people: []*domain.Person{{ID: personID, UserID: userID, Name: "Alice"}},
		byPers: map[uuid.UUID][]*domain.Photo{personID: {pBeach}},
	}

	svc := NewMemoryService(repo, nil, nil)

	matched, title, _, err := svc.resolvePhotosForMemory(context.Background(), userID, CreateMemoryRequest{
		Prompt: "Cinematic video of sunset at Goa with Alice",
	})
	if err != nil {
		t.Fatalf("resolvePhotosForMemory(prompt) failed: %v", err)
	}
	if len(matched) != 1 || matched[0].ID != pBeach.ID {
		t.Fatalf("expected pBeach only, got %+v", matched)
	}
	if title == "" {
		t.Fatalf("expected generated title")
	}
	if got := inferThemeFromPrompt("Cinematic video of sunset"); got != "cinematic" {
		t.Fatalf("inferThemeFromPrompt = %q, want cinematic", got)
	}

	byTag, tagTitle, _, err := svc.resolvePhotosForMemory(context.Background(), userID, CreateMemoryRequest{
		SourceType: "tag",
		SourceID:   "celebration",
	})
	if err != nil {
		t.Fatalf("resolvePhotosForMemory(tag) failed: %v", err)
	}
	if len(byTag) != 1 || byTag[0].ID != pIndoor.ID || tagTitle != "#celebration" {
		t.Fatalf("unexpected tag result: (%+v, %q)", byTag, tagTitle)
	}
}
