package service

import (
	"context"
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

type stubOrganizeRepo struct {
	repository.Repository
	mu      sync.Mutex
	albums  map[uuid.UUID]*domain.Album
	photos  map[uuid.UUID]*domain.Photo
	trips   map[uuid.UUID]*domain.Trip
	trashed []uuid.UUID
}

func (r *stubOrganizeRepo) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Photo
	for _, p := range r.photos {
		if p.UserID == userID && p.DeletedAt == nil {
			copyP := *p
			out = append(out, &copyP)
		}
	}
	return out, nil
}

func (r *stubOrganizeRepo) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.photos[id]; ok {
		return p, nil
	}
	return nil, os.ErrNotExist
}

func (r *stubOrganizeRepo) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Album
	for _, a := range r.albums {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (r *stubOrganizeRepo) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Photo
	for _, p := range r.photos {
		if p.DeletedAt == nil && p.AlbumID != nil && *p.AlbumID == albumID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *stubOrganizeRepo) CreateAlbum(ctx context.Context, album *domain.Album) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.albums[album.ID] = album
	return nil
}

func (r *stubOrganizeRepo) DeleteAlbum(ctx context.Context, albumID, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.albums, albumID)
	return nil
}

func (r *stubOrganizeRepo) MovePhotosToAlbum(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, albumID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range photoIDs {
		if p, ok := r.photos[id]; ok && p.UserID == userID {
			idCopy := albumID
			p.AlbumID = &idCopy
		}
	}
	return nil
}

func (r *stubOrganizeRepo) UpdatePhotoFile(ctx context.Context, photoID, userID uuid.UUID, filePath, fileHash string, metadata map[string]interface{}, updatedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.photos[photoID]; ok && p.UserID == userID {
		p.FilePath = filePath
		p.FileHash = fileHash
		p.Metadata = metadata
		p.UpdatedAt = updatedAt
	}
	return nil
}

func (r *stubOrganizeRepo) SoftDeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if p, ok := r.photos[id]; ok && p.UserID == userID {
		p.DeletedAt = &now
		r.trashed = append(r.trashed, id)
	}
	return nil
}

func TestOrganizeService_DuplicatesScanAndTrash(t *testing.T) {
	baseDir := t.TempDir()
	fsMgr, err := storage.NewFileSystemManager(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	alb1 := uuid.New()
	alb2 := uuid.New()

	sameBytes := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 16, 'J', 'F', 'I', 'F', 0, 1, 2, 3}
	f1 := filepath.Join(baseDir, "Camera Roll", "a.jpg")
	f2 := filepath.Join(baseDir, "Album Print", "b.jpg")
	_ = os.MkdirAll(filepath.Dir(f1), 0755)
	_ = os.MkdirAll(filepath.Dir(f2), 0755)
	_ = os.WriteFile(f1, sameBytes, 0644)
	_ = os.WriteFile(f2, sameBytes, 0644)

	pKeep := &domain.Photo{ID: uuid.New(), UserID: uid, AlbumID: &alb1, FilePath: f1, FileHash: "", IsFavorite: true, CreatedAt: time.Now()}
	pDup := &domain.Photo{ID: uuid.New(), UserID: uid, AlbumID: &alb2, FilePath: f2, FileHash: "", IsFavorite: false, CreatedAt: time.Now().Add(-time.Hour)}

	repo := &stubOrganizeRepo{
		albums: map[uuid.UUID]*domain.Album{
			alb1: {ID: alb1, UserID: uid, Title: "Camera Roll"},
			alb2: {ID: alb2, UserID: uid, Title: "Album Print"},
		},
		photos: map[uuid.UUID]*domain.Photo{pKeep.ID: pKeep, pDup.ID: pDup},
	}

	svc := NewOrganizeService(repo, fsMgr, nil)
	rep, err := svc.ScanDuplicates(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	if rep.DuplicateGroups != 1 || rep.RedundantCount != 1 {
		t.Fatalf("unexpected duplicate report: %+v", rep)
	}
	if rep.Groups[0].Keep.PhotoID != pKeep.ID {
		t.Fatalf("expected favorite photo to be keeper, got %s", rep.Groups[0].Keep.PhotoID)
	}

	trashed, err := svc.TrashDuplicates(context.Background(), uid, nil)
	if err != nil {
		t.Fatal(err)
	}
	if trashed != 1 || len(repo.trashed) != 1 || repo.trashed[0] != pDup.ID {
		t.Fatalf("expected only duplicate %s trashed, got %+v", pDup.ID, repo.trashed)
	}
}

func TestOrganizeService_ByMonthAndPlaceCreatesAlbumsAndMigratesFiles(t *testing.T) {
	baseDir := t.TempDir()
	libDir := t.TempDir()
	fsMgr, err := storage.NewFileSystemManager(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	fsMgr.LibraryRoot = libDir

	uid := uuid.New()
	srcAlb := uuid.New()

	storFile := filepath.Join(baseDir, "Camera Roll", "dec_trip.jpg")
	libFile := filepath.Join(libDir, "Scanned", "nov_home.jpg")
	_ = os.MkdirAll(filepath.Dir(storFile), 0755)
	_ = os.MkdirAll(filepath.Dir(libFile), 0755)
	_ = os.WriteFile(storFile, []byte("dec"), 0644)
	_ = os.WriteFile(libFile, []byte("nov"), 0644)

	pDec := &domain.Photo{
		ID:       uuid.New(),
		UserID:   uid,
		AlbumID:  &srcAlb,
		FilePath: storFile,
		Metadata: map[string]interface{}{
			"taken_at": "2026-12-10T10:00:00Z",
			"location": map[string]interface{}{"address": "Sample District, Metro City, Country"},
		},
	}
	pNov := &domain.Photo{
		ID:       uuid.New(),
		UserID:   uid,
		AlbumID:  &srcAlb,
		FilePath: libFile,
		Metadata: map[string]interface{}{"taken_at": "2026-11-05T10:00:00Z"},
	}

	repo := &stubOrganizeRepo{
		albums: map[uuid.UUID]*domain.Album{
			srcAlb: {ID: srcAlb, UserID: uid, Title: "Camera Roll"},
		},
		photos: map[uuid.UUID]*domain.Photo{pDec.ID: pDec, pNov.ID: pNov},
	}

	svc := NewOrganizeService(repo, fsMgr, nil)

	// 1. Preview by month
	prev, err := svc.PreviewOrganize(context.Background(), uid, OrganizeRequest{Mode: "month"})
	if err != nil {
		t.Fatal(err)
	}
	if !prev.DryRun || prev.AlbumsCreated != 2 || prev.PhotosMigrated != 2 {
		t.Fatalf("unexpected dry-run result: %+v", prev)
	}
	if _, err := os.Stat(storFile); err != nil {
		t.Fatalf("dry-run must not move file: %v", err)
	}

	// 2. Apply by month + prune empty source album
	res, err := svc.RunOrganize(context.Background(), uid, OrganizeRequest{
		Mode:             "month",
		PruneEmptyAlbums: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.AlbumsCreated != 2 || res.PhotosMigrated != 2 || res.FilesMoved != 1 || res.PrunedAlbums != 1 {
		t.Fatalf("unexpected organize result: %+v", res)
	}
	expectedMoved := filepath.Join(baseDir, "December 2026", "dec_trip.jpg")
	if _, err := os.Stat(expectedMoved); err != nil {
		t.Fatalf("expected storage file moved to %s: %v", expectedMoved, err)
	}
	if pDec.FilePath != expectedMoved {
		t.Fatalf("expected DB file_path updated to %s, got %s", expectedMoved, pDec.FilePath)
	}
	if _, err := os.Stat(libFile); err != nil {
		t.Fatalf("read-only library file must remain untouched on disk: %v", err)
	}

	// 3. Re-organize by Place (migrates pDec -> "Sample District, Metro City", skips pNov with no place)
	placeRes, err := svc.RunOrganize(context.Background(), uid, OrganizeRequest{Mode: "place"})
	if err != nil {
		t.Fatal(err)
	}
	if placeRes.AlbumsCreated != 1 || placeRes.PhotosMigrated != 1 || placeRes.Skipped != 1 {
		t.Fatalf("unexpected place organize result: %+v", placeRes)
	}
	expectedPlaceMoved := filepath.Join(baseDir, "Sample District, Metro City", "dec_trip.jpg")
	if _, err := os.Stat(expectedPlaceMoved); err != nil {
		t.Fatalf("expected file moved to Place folder %s: %v", expectedPlaceMoved, err)
	}
}

func (r *stubOrganizeRepo) GetAlbumByID(ctx context.Context, albumID uuid.UUID) (*domain.Album, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.albums[albumID]; ok {
		return a, nil
	}
	return nil, os.ErrNotExist
}

func (r *stubOrganizeRepo) CreateTrip(ctx context.Context, trip *domain.Trip) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.trips == nil {
		r.trips = map[uuid.UUID]*domain.Trip{}
	}
	r.trips[trip.ID] = trip
	return nil
}

func (r *stubOrganizeRepo) ListTrips(ctx context.Context, userID uuid.UUID) ([]*domain.Trip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Trip
	for _, tr := range r.trips {
		if tr.UserID == userID {
			out = append(out, tr)
		}
	}
	return out, nil
}

func (r *stubOrganizeRepo) GetTrip(ctx context.Context, id, userID uuid.UUID) (*domain.Trip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tr, ok := r.trips[id]; ok && tr.UserID == userID {
		return tr, nil
	}
	return nil, os.ErrNotExist
}

func (r *stubOrganizeRepo) UpdateTripAlbum(ctx context.Context, id, userID uuid.UUID, albumID *uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tr, ok := r.trips[id]; ok && tr.UserID == userID {
		tr.AlbumID = albumID
	}
	return nil
}

func (r *stubOrganizeRepo) DeleteTrip(ctx context.Context, id, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.trips, id)
	return nil
}

func TestOrganizeService_TripsDateRangeCreatesAlbumAndMigrates(t *testing.T) {
	baseDir := t.TempDir()
	fsMgr, err := storage.NewFileSystemManager(baseDir)
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	inboxAlb := uuid.New()

	f1 := filepath.Join(baseDir, "Camera Roll", "day1.jpg")
	f2 := filepath.Join(baseDir, "Camera Roll", "day3.jpg")
	fOutside := filepath.Join(baseDir, "Camera Roll", "earlier.jpg")
	_ = os.MkdirAll(filepath.Dir(f1), 0755)
	_ = os.WriteFile(f1, []byte("1"), 0644)
	_ = os.WriteFile(f2, []byte("2"), 0644)
	_ = os.WriteFile(fOutside, []byte("0"), 0644)

	p1 := &domain.Photo{ID: uuid.New(), UserID: uid, AlbumID: &inboxAlb, FilePath: f1, Metadata: map[string]interface{}{"taken_at": "2026-12-10T09:00:00Z"}}
	p2 := &domain.Photo{ID: uuid.New(), UserID: uid, AlbumID: &inboxAlb, FilePath: f2, Metadata: map[string]interface{}{"taken_at": "2026-12-12T22:30:00Z"}}
	pOut := &domain.Photo{ID: uuid.New(), UserID: uid, AlbumID: &inboxAlb, FilePath: fOutside, Metadata: map[string]interface{}{"taken_at": "2026-11-30T10:00:00Z"}}

	repo := &stubOrganizeRepo{
		albums: map[uuid.UUID]*domain.Album{inboxAlb: {ID: inboxAlb, UserID: uid, Title: "Camera Roll"}},
		photos: map[uuid.UUID]*domain.Photo{p1.ID: p1, p2.ID: p2, pOut.ID: pOut},
	}
	svc := NewOrganizeService(repo, fsMgr, nil)

	prev, err := svc.PreviewTrip(context.Background(), uid, TripRequest{
		Title: "Coastal Escape", StartDate: "2026-12-10", EndDate: "2026-12-12",
	})
	if err != nil {
		t.Fatal(err)
	}
	if prev.MatchingCount != 2 {
		t.Fatalf("expected 2 matching trip photos, got %d", prev.MatchingCount)
	}

	res, err := svc.CreateTrip(context.Background(), uid, TripRequest{
		Title: "Coastal Escape", StartDate: "2026-12-10", EndDate: "2026-12-12",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.PhotosMigrated != 2 || res.FilesMoved != 2 || res.Album == nil || res.Album.Title != "Coastal Escape" {
		t.Fatalf("unexpected CreateTrip result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(baseDir, "Coastal Escape", "day1.jpg")); err != nil {
		t.Fatalf("expected day1.jpg migrated to Coastal Escape folder: %v", err)
	}
	if *pOut.AlbumID != inboxAlb {
		t.Fatalf("outside-range photo should stay in Camera Roll")
	}

	// Add a late-synced photo within trip dates and verify SyncTrip migrates it too.
	fLate := filepath.Join(baseDir, "Camera Roll", "day2_late.jpg")
	_ = os.WriteFile(fLate, []byte("late"), 0644)
	pLate := &domain.Photo{ID: uuid.New(), UserID: uid, AlbumID: &inboxAlb, FilePath: fLate, Metadata: map[string]interface{}{"taken_at": "2026-12-11T15:00:00Z"}}
	repo.photos[pLate.ID] = pLate

	syncRes, err := svc.SyncTrip(context.Background(), uid, res.Trip.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if syncRes.PhotosMigrated != 1 || *pLate.AlbumID != res.Album.ID {
		t.Fatalf("expected SyncTrip to migrate 1 late photo, got %+v", syncRes)
	}
}
