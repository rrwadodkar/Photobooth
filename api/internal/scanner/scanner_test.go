package scanner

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
)

type stubScannerRepo struct {
	repository.Repository
	mu     sync.Mutex
	user   *domain.User
	users  map[uuid.UUID]*domain.User
	albums []*domain.Album
	photos []*domain.Photo
}

func (r *stubScannerRepo) GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	if r.users != nil {
		if u, ok := r.users[id]; ok {
			return u, nil
		}
	}
	if r.user != nil && r.user.ID == id {
		return r.user, nil
	}
	return nil, os.ErrNotExist
}

func (r *stubScannerRepo) UpdateUserLibraryFolder(ctx context.Context, userID uuid.UUID, folder string) error {
	if r.users == nil {
		r.users = map[uuid.UUID]*domain.User{}
	}
	if u, ok := r.users[userID]; ok {
		u.LibraryFolder = folder
	}
	return nil
}

func (r *stubScannerRepo) GetUserByLogin(ctx context.Context, identifier string) (*domain.User, error) {
	return r.user, nil
}

func (r *stubScannerRepo) GetUserByUsername(ctx context.Context, username string) (*domain.User, error) {
	return r.user, nil
}

func (r *stubScannerRepo) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Photo
	for _, p := range r.photos {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *stubScannerRepo) ListFilePathsWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	seen := map[string]bool{}
	for _, p := range r.photos {
		if p != nil && len(p.FilePath) >= len(prefix) && p.FilePath[:len(prefix)] == prefix {
			if !seen[p.FilePath] {
				seen[p.FilePath] = true
				out = append(out, p.FilePath)
			}
		}
	}
	return out, nil
}

func (r *stubScannerRepo) CreateAlbum(ctx context.Context, album *domain.Album) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.albums = append(r.albums, album)
	return nil
}

func (r *stubScannerRepo) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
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

func (r *stubScannerRepo) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Photo
	for _, p := range r.photos {
		if p.AlbumID != nil && *p.AlbumID == albumID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *stubScannerRepo) CreatePhoto(ctx context.Context, photo *domain.Photo) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.photos = append(r.photos, photo)
	return nil
}

func (r *stubScannerRepo) MovePhotosToAlbum(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, albumID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	idSet := make(map[uuid.UUID]struct{}, len(photoIDs))
	for _, id := range photoIDs {
		idSet[id] = struct{}{}
	}
	for _, p := range r.photos {
		if p.UserID == userID {
			if _, ok := idSet[p.ID]; ok {
				dest := albumID
				p.AlbumID = &dest
			}
		}
	}
	return nil
}

func (r *stubScannerRepo) DeleteAlbum(ctx context.Context, albumID uuid.UUID, userID uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	filtered := make([]*domain.Album, 0, len(r.albums))
	for _, a := range r.albums {
		if a.ID == albumID && a.UserID == userID {
			continue
		}
		filtered = append(filtered, a)
	}
	r.albums = filtered
	return nil
}

func TestScannerNewAndActiveJob(t *testing.T) {
	userID := uuid.New()
	albumID := uuid.New()
	libDir := t.TempDir()
	// Put a tiny valid PNG header + 1 existing file so Total, Indexed, and Skipped are exercised.
	subDir := filepath.Join(libDir, "Trip")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}
	if err := os.WriteFile(filepath.Join(subDir, "a.png"), pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	alreadyPath := filepath.Clean(filepath.Join(subDir, "b.png"))
	if err := os.WriteFile(alreadyPath, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}

	repo := &stubScannerRepo{
		user:   &domain.User{ID: userID, Username: "ingest"},
		albums: []*domain.Album{{ID: albumID, UserID: userID, Title: "Scans"}},
		photos: []*domain.Photo{{ID: uuid.New(), UserID: userID, AlbumID: &albumID, FilePath: alreadyPath}},
	}

	sc := New(repo, nil, nil, Config{LibraryRoot: libDir})
	if sc.jobs == nil {
		t.Fatal("expected jobs map to be initialized")
	}
	if sc.ActiveJob() != nil || sc.LatestJob() != nil {
		t.Fatal("expected ActiveJob and LatestJob to be nil before any scan")
	}

	// Cancel the request context immediately after ScanNow; background scan should still complete.
	reqCtx, cancel := context.WithCancel(context.Background())
	res, err := sc.ScanNow(reqCtx)
	cancel()
	if err != nil {
		t.Fatalf("ScanNow failed: %v", err)
	}
	if res.Status != "started" || res.JobID == uuid.Nil {
		t.Fatalf("unexpected ScanResult: %+v", res)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job := sc.LatestJob()
		if job != nil && !job.Active && job.Status == "completed" {
			if job.Total != 2 || job.Seen != 2 || job.Indexed != 1 || job.Skipped != 1 || job.Failed != 0 {
				t.Fatalf("unexpected job counts: %+v", job)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("background scan did not complete after request context cancellation")
}

func TestScanner_ScanNowForUser(t *testing.T) {
	ingestID := uuid.New()
	targetUserID := uuid.New()
	ingestAlbumID := uuid.New()
	libDir := t.TempDir()
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}
	filePath := filepath.Clean(filepath.Join(libDir, "sample.png"))
	if err := os.WriteFile(filePath, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}

	repo := &stubScannerRepo{
		user:   &domain.User{ID: ingestID, Username: "ingest"},
		albums: []*domain.Album{{ID: ingestAlbumID, UserID: ingestID, Title: "Scans"}},
		photos: []*domain.Photo{{ID: uuid.New(), UserID: ingestID, AlbumID: &ingestAlbumID, FilePath: filePath}},
	}

	sc := New(repo, nil, nil, Config{LibraryRoot: libDir})
	res, err := sc.ScanNowForUser(context.Background(), targetUserID)
	if err != nil {
		t.Fatalf("ScanNowForUser failed: %v", err)
	}
	if res.Status != "started" {
		t.Fatalf("expected started, got %+v", res)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job := sc.LatestJobForUser(targetUserID)
		if job != nil && !job.Active && job.Status == "completed" {
			if job.UserID != targetUserID || job.Indexed != 1 || job.Skipped != 0 {
				t.Fatalf("expected 1 newly indexed for target user, got %+v", job)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("per-user scan did not complete in time")
}

func TestScanner_UserCustomFolderAndTraversalGuard(t *testing.T) {
	libDir := t.TempDir()
	userA := uuid.New()
	userB := uuid.New()

	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}
	famDir := filepath.Join(libDir, "Family")
	trvDir := filepath.Join(libDir, "Travel")
	if err := os.MkdirAll(famDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(trvDir, 0755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(famDir, "f1.png"), pngBytes, 0644)
	_ = os.WriteFile(filepath.Join(famDir, "f2.png"), pngBytes, 0644)
	_ = os.WriteFile(filepath.Join(trvDir, "t1.png"), pngBytes, 0644)

	repo := &stubScannerRepo{
		users: map[uuid.UUID]*domain.User{
			userA: {ID: userA, Username: "alice", LibraryFolder: "Family"},
			userB: {ID: userB, Username: "bob", LibraryFolder: "Travel"},
		},
	}

	sc := New(repo, nil, nil, Config{LibraryRoot: libDir})

	// Traversal must be rejected.
	if _, err := sc.ResolveUserRoot("../outside"); err == nil {
		t.Fatal("expected traversal path to be rejected")
	}
	opts, err := sc.ListSubfolders()
	if err != nil || len(opts) < 3 {
		t.Fatalf("expected root + 2 subfolder options, got %+v (err=%v)", opts, err)
	}

	// Scan for userA -> only sees Family's 2 files and creates "Family" album.
	if _, err := sc.ScanNowForUser(context.Background(), userA); err != nil {
		t.Fatalf("scan userA failed: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job := sc.LatestJobForUser(userA)
		if job != nil && !job.Active && job.Status == "completed" {
			if job.Indexed != 2 || job.Total != 2 {
				t.Fatalf("expected userA to index 2 files, got %+v", job)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Scan for userB -> only sees Travel's 1 file.
	if _, err := sc.ScanNowForUser(context.Background(), userB); err != nil {
		t.Fatalf("scan userB failed: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job := sc.LatestJobForUser(userB)
		if job != nil && !job.Active && job.Status == "completed" {
			if job.Indexed != 1 || job.Total != 1 {
				t.Fatalf("expected userB to index 1 file, got %+v", job)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("userB scan did not finish in time")
}

func TestScanner_SubfolderAlbumsAndEmptySubfolderIgnored(t *testing.T) {
	libDir := t.TempDir()
	userID := uuid.New()
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}

	dirA := filepath.Join(libDir, "Album Print")
	dirB := filepath.Join(libDir, "Summer Trip")
	dirEmpty := filepath.Join(libDir, "Empty Folder")
	for _, d := range []string{dirA, dirB, dirEmpty} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(dirA, "a1.png"), pngBytes, 0644)
	_ = os.WriteFile(filepath.Join(dirB, "b1.png"), pngBytes, 0644)
	_ = os.WriteFile(filepath.Join(dirB, "b2.png"), pngBytes, 0644)

	repo := &stubScannerRepo{
		users: map[uuid.UUID]*domain.User{
			userID: {ID: userID, Username: "alex"},
		},
	}
	sc := New(repo, nil, nil, Config{LibraryRoot: libDir})
	if _, err := sc.ScanNowForUser(context.Background(), userID); err != nil {
		t.Fatalf("ScanNowForUser failed: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		job := sc.LatestJobForUser(userID)
		if job != nil && !job.Active && job.Status == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	albums, _ := repo.GetAlbumsByUserID(context.Background(), userID)
	if len(albums) != 2 {
		t.Fatalf("expected 2 subfolder albums (no Empty Folder or Scans), got %d: %+v", len(albums), albums)
	}
	counts := map[string]int{}
	for _, a := range albums {
		photos, _ := repo.GetPhotosByAlbumID(context.Background(), a.ID)
		counts[a.Title] = len(photos)
	}
	if counts["Album Print"] != 1 || counts["Summer Trip"] != 2 {
		t.Fatalf("unexpected album counts: %+v", counts)
	}
}

func TestScanner_ReconcileScansAlbumSplitsBySubfolder(t *testing.T) {
	libDir := t.TempDir()
	userID := uuid.New()
	scansID := uuid.New()

	repo := &stubScannerRepo{
		albums: []*domain.Album{{ID: scansID, UserID: userID, Title: "Scans"}},
		photos: []*domain.Photo{
			{ID: uuid.New(), UserID: userID, AlbumID: &scansID, FilePath: filepath.Join(libDir, "Album Print", "p1.jpg")},
			{ID: uuid.New(), UserID: userID, AlbumID: &scansID, FilePath: filepath.Join(libDir, "Summer Trip", "p2.jpg")},
			{ID: uuid.New(), UserID: userID, AlbumID: &scansID, FilePath: filepath.Join(libDir, "Summer Trip", "p3.jpg")},
		},
	}

	sc := New(repo, nil, nil, Config{LibraryRoot: libDir, Album: "Scans"})
	if !sc.NeedsLegacyScansReconcile(repo.albums) {
		t.Fatal("expected NeedsLegacyScansReconcile to return true when Scans album is present")
	}
	changed, err := sc.ReconcileScansAlbum(context.Background(), userID)
	if err != nil {
		t.Fatalf("ReconcileScansAlbum failed: %v", err)
	}
	if !changed {
		t.Fatal("expected ReconcileScansAlbum to move photos into subfolder albums")
	}

	albums, _ := repo.GetAlbumsByUserID(context.Background(), userID)
	if len(albums) != 2 {
		t.Fatalf("expected legacy Scans album removed leaving 2 subfolder albums, got %d: %+v", len(albums), albums)
	}
	counts := map[string]int{}
	for _, a := range albums {
		photos, _ := repo.GetPhotosByAlbumID(context.Background(), a.ID)
		counts[a.Title] = len(photos)
	}
	if counts["Album Print"] != 1 || counts["Summer Trip"] != 2 {
		t.Fatalf("unexpected reconciled album counts: %+v", counts)
	}
}

func TestScanner_WatcherAutoDetectsNewSubfolderAndFile(t *testing.T) {
	libDir := t.TempDir()
	userID := uuid.New()
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}

	repo := &stubScannerRepo{
		user: &domain.User{ID: userID, Username: "ingest"},
	}
	sc := New(repo, nil, nil, Config{
		LibraryRoot:   libDir,
		Username:      "ingest",
		Interval:      time.Hour,
		WatchInterval: 80 * time.Millisecond,
		WatchDebounce: 40 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sc.Run(ctx)

	// Wait until initial scan completes so watcher loop is active.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if job := sc.LatestJobForUser(userID); job != nil && !job.Active && job.Status == "completed" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Create a new subfolder and drop an image into it while Run() is watching.
	goaDir := filepath.Join(libDir, "Goa")
	if err := os.MkdirAll(goaDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goaDir, "sunset.png"), pngBytes, 0644); err != nil {
		t.Fatal(err)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		albums, _ := repo.GetAlbumsByUserID(context.Background(), userID)
		photos, _ := repo.ListPhotosByUser(context.Background(), userID)
		if len(albums) == 1 && albums[0].Title == "Goa" && len(photos) == 1 && sc.RevisionForUser(userID) > 0 {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	albums, _ := repo.GetAlbumsByUserID(context.Background(), userID)
	photos, _ := repo.ListPhotosByUser(context.Background(), userID)
	job := sc.LatestJobForUser(userID)
	t.Fatalf("watcher did not auto-index new subfolder and photo in time; rev=%d albums=%d photos=%d job=%+v", sc.RevisionForUser(userID), len(albums), len(photos), job)
}

func TestScanner_UnifiedFolderSkipsUploadedStoragePhotos(t *testing.T) {
	sharedDir := t.TempDir()
	mountMirrorDir := t.TempDir()
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R', 0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0}

	ingestID := uuid.New()
	ownerID := uuid.New()
	camRollID := uuid.New()

	// Uploaded photo in sharedDir/Camera Roll/mobile.png, also visible via
	// mountMirrorDir/Camera Roll/mobile.png with identical size & modtime
	// (simulating Docker bind mounts /data/storage and /library pointing at the same host dir).
	if err := os.MkdirAll(filepath.Join(sharedDir, "Camera Roll"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(mountMirrorDir, "Camera Roll"), 0755); err != nil {
		t.Fatal(err)
	}
	storFile := filepath.Join(sharedDir, "Camera Roll", "mobile.png")
	libMirrorFile := filepath.Join(mountMirrorDir, "Camera Roll", "mobile.png")
	if err := os.WriteFile(storFile, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(libMirrorFile, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	_ = os.Chtimes(storFile, ts, ts)
	_ = os.Chtimes(libMirrorFile, ts, ts)

	// Unmanaged photo copied manually onto disk (e.g. GoPro folder in C:\photos\Trip)
	if err := os.MkdirAll(filepath.Join(mountMirrorDir, "Trip"), 0755); err != nil {
		t.Fatal(err)
	}
	tripFile := filepath.Join(mountMirrorDir, "Trip", "beach.png")
	if err := os.WriteFile(tripFile, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}

	repo := &stubScannerRepo{
		user: &domain.User{ID: ingestID, Username: "ingest"},
		users: map[uuid.UUID]*domain.User{
			ingestID: {ID: ingestID, Username: "ingest"},
			ownerID:  {ID: ownerID, Username: "owner"},
		},
		albums: []*domain.Album{
			{ID: camRollID, UserID: ownerID, Title: "Camera Roll"},
		},
		photos: []*domain.Photo{
			{ID: uuid.New(), UserID: ownerID, AlbumID: &camRollID, FilePath: storFile},
		},
	}

	sc := New(repo, nil, nil, Config{
		LibraryRoot: mountMirrorDir,
		StorageRoot: sharedDir,
		Username:    "ingest",
	})
	if err := sc.EnsureTargets(context.Background()); err != nil {
		t.Fatal(err)
	}
	seen, indexed, err := sc.runScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if seen != 2 {
		t.Fatalf("expected seen=2, got %d", seen)
	}
	if indexed != 1 {
		t.Fatalf("expected only unmanaged Trip/beach.png to be indexed (indexed=1), got %d", indexed)
	}

	ingestPhotos, _ := repo.ListPhotosByUser(context.Background(), ingestID)
	if len(ingestPhotos) != 1 || ingestPhotos[0].FilePath != tripFile {
		t.Fatalf("expected ingest to own only Trip/beach.png, got %+v", ingestPhotos)
	}

	// Same-path unified test: owner scanning "Camera Roll" directly must also skip mobile.png
	scSame := New(repo, nil, nil, Config{
		LibraryRoot: sharedDir,
		StorageRoot: sharedDir,
		Username:    "ingest",
	})
	seen2, indexed2, err := scSame.scanOnceForTarget(context.Background(), &domain.ScanJob{ID: uuid.New()}, filepath.Join(sharedDir, "Camera Roll"), ownerID, map[string]indexedEntry{})
	if err != nil {
		t.Fatal(err)
	}
	if seen2 != 1 || indexed2 != 0 {
		t.Fatalf("expected owner scan on Camera Roll to skip already-stored upload (seen=1, indexed=0), got seen=%d indexed=%d", seen2, indexed2)
	}

	// Simulate an active in-flight upload on disk whose DB row isn't committed yet.
	inFlightStor := filepath.Join(sharedDir, "Camera Roll", "inflight.png")
	inFlightLib := filepath.Join(mountMirrorDir, "Camera Roll", "inflight.png")
	if err := os.WriteFile(inFlightStor, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inFlightLib, pngBytes, 0644); err != nil {
		t.Fatal(err)
	}
	scInFlight := New(repo, nil, nil, Config{
		LibraryRoot: mountMirrorDir,
		StorageRoot: sharedDir,
		Username:    "ingest",
		IsStorageInFlight: func(p string) bool {
			return filepath.Clean(p) == inFlightStor
		},
	})
	_ = scInFlight.EnsureTargets(context.Background())
	_ = scInFlight.loadIndexed(context.Background())
	_, indexed3, err := scInFlight.runScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if indexed3 != 0 {
		t.Fatalf("expected in-flight upload to be skipped by scanner, got indexed=%d", indexed3)
	}
}
