package service

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

type stubSpamRepo struct {
	repository.Repository
	rows         []domain.SpamScanRow
	photos       map[uuid.UUID]*domain.Photo
	softDeleted  []uuid.UUID
	updateCalls  int
}

func (r *stubSpamRepo) ScanSpamCandidates(ctx context.Context, userID uuid.UUID) ([]domain.SpamScanRow, error) {
	return r.rows, nil
}

func (r *stubSpamRepo) UpdatePhotoSpamStatus(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, status, reason string) (int, error) {
	r.updateCalls++
	n := 0
	for _, id := range photoIDs {
		if ph, ok := r.photos[id]; ok && ph.UserID == userID {
			ph.SpamStatus = status
			ph.SpamReason = reason
			n++
		}
	}
	return n, nil
}

func (r *stubSpamRepo) ListSpamPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	var out []*domain.Photo
	for _, ph := range r.photos {
		if ph.UserID == userID && ph.DeletedAt == nil && ph.SpamStatus == "spam" {
			out = append(out, ph)
		}
	}
	return out, nil
}

func (r *stubSpamRepo) SoftDeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	r.softDeleted = append(r.softDeleted, id)
	return nil
}

func TestClassifyCandidate(t *testing.T) {
	uid := uuid.New()

	cases := []struct {
		name       string
		row        domain.SpamScanRow
		wantStatus string
		wantReason string
	}{
		{
			name: "meme tag flagged even if face detected",
			row: domain.SpamScanRow{
				Photo:       &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/a.jpg", Metadata: map[string]interface{}{"tags": []string{"meme"}}},
				FaceScanned: true,
				FaceCount:   1,
			},
			wantStatus: "spam",
			wantReason: "meme",
		},
		{
			name: "screenshot filename flagged",
			row: domain.SpamScanRow{
				Photo: &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/Screenshot_20261214.png"},
			},
			wantStatus: "spam",
			wantReason: "screenshot",
		},
		{
			name: "zero faces after scan flagged",
			row: domain.SpamScanRow{
				Photo:       &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/food.jpg"},
				FaceScanned: true,
				FaceCount:   0,
				TagCount:    0,
			},
			wantStatus: "spam",
			wantReason: "no_faces",
		},
		{
			name: "photo with detected faces stays clean",
			row: domain.SpamScanRow{
				Photo:       &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/family.jpg"},
				FaceScanned: true,
				FaceCount:   2,
			},
			wantStatus: "",
			wantReason: "",
		},
		{
			name: "favorite photo never flagged",
			row: domain.SpamScanRow{
				Photo:       &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/sunset.jpg", IsFavorite: true},
				FaceScanned: true,
				FaceCount:   0,
			},
			wantStatus: "",
			wantReason: "",
		},
		{
			name: "user whitelisted not_spam preserved",
			row: domain.SpamScanRow{
				Photo:       &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/sunset.jpg", SpamStatus: "not_spam"},
				FaceScanned: true,
				FaceCount:   0,
			},
			wantStatus: "not_spam",
			wantReason: "",
		},
		{
			name: "video ignored by image spam classifier",
			row: domain.SpamScanRow{
				Photo:       &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/clip.mp4", Metadata: map[string]interface{}{"media_type": "video"}},
				FaceScanned: true,
				FaceCount:   0,
			},
			wantStatus: "",
			wantReason: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, rsn := ClassifyCandidate(tc.row)
			if st != tc.wantStatus || rsn != tc.wantReason {
				t.Fatalf("got (%q, %q), want (%q, %q)", st, rsn, tc.wantStatus, tc.wantReason)
			}
		})
	}
}

func TestSpamService_ScanMarkNotSpamAndTrash(t *testing.T) {
	uid := uuid.New()
	pMeme := &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/m.jpg", Metadata: map[string]interface{}{"description": "A funny meme with text caption"}}
	pNoFace := &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/wall.jpg"}
	pFamily := &domain.Photo{ID: uuid.New(), UserID: uid, FilePath: "/data/storage/fam.jpg"}

	repo := &stubSpamRepo{
		photos: map[uuid.UUID]*domain.Photo{pMeme.ID: pMeme, pNoFace.ID: pNoFace, pFamily.ID: pFamily},
		rows: []domain.SpamScanRow{
			{Photo: pMeme, FaceScanned: true, FaceCount: 0},
			{Photo: pNoFace, FaceScanned: true, FaceCount: 0},
			{Photo: pFamily, FaceScanned: true, FaceCount: 3},
		},
	}
	svc := NewSpamService(repo)
	sum, err := svc.ScanUser(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Scanned != 3 || sum.SpamCount != 2 || sum.NewlyFlagged != 2 {
		t.Fatalf("unexpected scan summary: %+v", sum)
	}

	if _, err := svc.MarkNotSpam(context.Background(), uid, []uuid.UUID{pNoFace.ID}); err != nil {
		t.Fatal(err)
	}
	sum2, err := svc.ScanUser(context.Background(), uid)
	if err != nil {
		t.Fatal(err)
	}
	if sum2.SpamCount != 1 {
		t.Fatalf("expected whitelisted photo to remain out of spam, got count=%d", sum2.SpamCount)
	}

	trashed, err := svc.MoveToTrash(context.Background(), uid, nil)
	if err != nil {
		t.Fatal(err)
	}
	if trashed != 1 || len(repo.softDeleted) != 1 || repo.softDeleted[0] != pMeme.ID {
		t.Fatalf("expected only pMeme moved to trash, trashed=%d deleted=%v", trashed, repo.softDeleted)
	}
}
