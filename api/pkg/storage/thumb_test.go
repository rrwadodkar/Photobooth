package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"

	"github.com/google/uuid"
)

func TestSavePhotoWithHashAndEnsureThumbnail(t *testing.T) {
	base := t.TempDir()
	mgr, err := NewFileSystemManager(base)
	if err != nil {
		t.Fatalf("NewFileSystemManager: %v", err)
	}

	// Build a 1000x500 JPEG image in memory.
	srcImg := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	for y := 0; y < 500; y++ {
		for x := 0; x < 1000; x++ {
			srcImg.Set(x, y, color.RGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, srcImg, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	raw := buf.Bytes()
	wantSum := sha256.Sum256(raw)
	wantHash := hex.EncodeToString(wantSum[:])

	userID, albumID, photoID := uuid.New(), uuid.New(), uuid.New()
	savedPath, gotHash, err := mgr.SavePhotoWithHash(userID, albumID, photoID, bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("SavePhotoWithHash: %v", err)
	}
	if gotHash != wantHash {
		t.Errorf("hash = %q, want %q", gotHash, wantHash)
	}

	thumbPath, err := mgr.EnsureThumbnail(photoID, savedPath)
	if err != nil {
		t.Fatalf("EnsureThumbnail: %v", err)
	}
	tf, err := os.Open(thumbPath)
	if err != nil {
		t.Fatalf("open thumb: %v", err)
	}
	cfg, _, err := image.DecodeConfig(tf)
	tf.Close()
	if err != nil {
		t.Fatalf("decode thumb config: %v", err)
	}
	if cfg.Width != defaultThumbMaxEdge || cfg.Height != defaultThumbMaxEdge/2 {
		t.Errorf("thumb size = %dx%d, want %dx%d", cfg.Width, cfg.Height, defaultThumbMaxEdge, defaultThumbMaxEdge/2)
	}

	mgr.DeleteThumbnail(photoID)
	if _, err := os.Stat(thumbPath); !os.IsNotExist(err) {
		t.Errorf("expected thumbnail to be deleted")
	}
}

func TestOrientationAndFaceAvatarCrop(t *testing.T) {
	base := t.TempDir()
	mgr, err := NewFileSystemManager(base)
	if err != nil {
		t.Fatalf("NewFileSystemManager: %v", err)
	}

	// Verify orientation 6 (90 CW) swaps 4x2 -> 2x4.
	wide := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	rotated := applyOrientation(wide, 6)
	if rotated.Bounds().Dx() != 2 || rotated.Bounds().Dy() != 4 {
		t.Fatalf("oriented size = %dx%d, want 2x4", rotated.Bounds().Dx(), rotated.Bounds().Dy())
	}

	// Verify EnsureFaceAvatar crops and produces 192x192 JPEG.
	srcImg := image.NewRGBA(image.Rect(0, 0, 400, 400))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, srcImg, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	userID, albumID, photoID, personID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	savedPath, _, err := mgr.SavePhotoWithHash(userID, albumID, photoID, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	avatarPath, err := mgr.EnsureFaceAvatar(personID, savedPath, [4]float64{0.25, 0.25, 0.3, 0.3})
	if err != nil {
		t.Fatalf("EnsureFaceAvatar: %v", err)
	}
	af, err := os.Open(avatarPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(af)
	af.Close()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Width != defaultAvatarSize || cfg.Height != defaultAvatarSize {
		t.Errorf("avatar size = %dx%d, want %dx%d", cfg.Width, cfg.Height, defaultAvatarSize, defaultAvatarSize)
	}
}
