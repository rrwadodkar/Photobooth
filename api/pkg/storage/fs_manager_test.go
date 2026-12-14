package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestFileSystemManager_SavePhoto_And_Security(t *testing.T) {
	// Setup: Use a temporary directory for testing
	testDir, err := os.MkdirTemp("", "fs_test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(testDir)

	// Initialize the manager in the temp directory
	manager, err := NewFileSystemManager(testDir)
	if err != nil {
		t.Fatalf("Failed to initialize FileSystemManager: %v", err)
	}

	// Mock UUIDs
	mockUserID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	mockAlbumID := uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	mockPhotoID := uuid.MustParse("cccccccc-cccc-cccc-cccc-cccccccccccc")

	// Test Case 1: Successful Save and Retrieval
	photoContent := bytes.NewBufferString("This is test image data.")
	savedPath, err := manager.SavePhoto(mockUserID, mockAlbumID, mockPhotoID, photoContent)
	if err != nil {
		t.Fatalf("SavePhoto failed unexpectedly: %v", err)
	}

	// Verify file exists and content is correct
	contentBytes, readErr := os.ReadFile(savedPath)
	if readErr != nil {
		t.Fatalf("Failed to read saved file: %v", readErr)
	}
	if string(contentBytes) != "This is test image data." {
		t.Errorf("Content mismatch. Expected 'This is test image data.', got '%s'", string(contentBytes))
	}

	// Test Case 2: Security Check - Directory Traversal Attempt
	// The malicious path attempts to write outside the test directory.
	// We test canonicalizePath directly as a sanity check for traversal defense
	_, err = manager.canonicalizePath("../../../etc/passwd")
	if err == nil {
		t.Error("Expected canonicalizePath to fail on path traversal, but it succeeded.")
	} else if !strings.Contains(err.Error(), "path traversal attempt detected") {
		t.Errorf("Expected traversal error, got unexpected error: %v", err)
	}

	// Test Case 3: Clean up
	if err := os.Remove(savedPath); err != nil {
		t.Errorf("Cleanup failed: %v", err)
	}
}

func TestFileSystemManager_SaveNamedPhotoAndCachePath(t *testing.T) {
	baseDir := t.TempDir()
	cacheDir := t.TempDir()
	mgr, err := NewFileSystemManager(baseDir)
	if err != nil {
		t.Fatalf("NewFileSystemManager: %v", err)
	}
	mgr.CachePath = cacheDir

	id1 := uuid.New()
	p1, _, err := mgr.SaveNamedPhotoWithHash("Camera Roll", "../../IMG_001.jpg", ".jpg", id1, bytes.NewBufferString("jpeg-one"))
	if err != nil {
		t.Fatalf("SaveNamedPhotoWithHash 1: %v", err)
	}
	want1 := filepath.Join(baseDir, "Camera Roll", "IMG_001.jpg")
	if p1 != want1 {
		t.Errorf("got path %q, want %q", p1, want1)
	}

	// Collision with same filename gets a deterministic suffix instead of overwriting.
	id2 := uuid.New()
	p2, _, err := mgr.SaveNamedPhotoWithHash("Camera Roll", "IMG_001.jpg", ".jpg", id2, bytes.NewBufferString("jpeg-two"))
	if err != nil {
		t.Fatalf("SaveNamedPhotoWithHash 2: %v", err)
	}
	if p2 == p1 || filepath.Dir(p2) != filepath.Join(baseDir, "Camera Roll") || filepath.Ext(p2) != ".jpg" {
		t.Errorf("unexpected collision path: %q", p2)
	}

	// Thumbnails and videos isolate into CachePath when configured.
	thumb := mgr.ThumbnailPath(id1)
	if !strings.HasPrefix(thumb, cacheDir) {
		t.Errorf("expected thumbnail under CachePath %q, got %q", cacheDir, thumb)
	}
	vidPath, err := mgr.SaveVideo(uuid.New(), uuid.New(), []byte("mp4-bytes"))
	if err != nil {
		t.Fatalf("SaveVideo: %v", err)
	}
	if !strings.HasPrefix(vidPath, cacheDir) {
		t.Errorf("expected video under CachePath %q, got %q", cacheDir, vidPath)
	}
	if _, err := mgr.SafePath(vidPath); err != nil {
		t.Errorf("SafePath failed for video in CachePath: %v", err)
	}
}
