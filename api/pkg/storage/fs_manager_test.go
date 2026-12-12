package storage

import (
	"bytes"
	"os"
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
