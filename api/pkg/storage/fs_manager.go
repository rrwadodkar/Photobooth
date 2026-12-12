package storage

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// FileSystemManager handles storage operations on the local filesystem.
type FileSystemManager struct {
	BasePath string

	// LibraryRoot is an optional read-only directory (e.g. a mounted photo
	// folder) whose absolute paths are referenced in place rather than copied
	// into the storage base. When set, Resolve() allows paths under it.
	LibraryRoot string

	mu                sync.RWMutex
	extraLibraryRoots []string
}

// NewFileSystemManager creates a new FileSystemManager with a given base path.
func NewFileSystemManager(basePath string) (*FileSystemManager, error) {
	// Ensure base path exists
	if _, err := os.Stat(basePath); os.IsNotExist(err) {
		if err := os.MkdirAll(basePath, 0755); err != nil {
			return nil, fmt.Errorf("failed to create base path %s: %w", basePath, err)
		}
	}

	return &FileSystemManager{BasePath: basePath}, nil
}

// SavePhoto saves a photo file to the directory structure: basePath/userID/albumID/photoID.
// It returns the full path to the saved file.
func (m *FileSystemManager) SavePhoto(userID, albumID, photoID uuid.UUID, content io.Reader) (string, error) {
	// Construct the directory path
	dirPath := filepath.Join(m.BasePath, userID.String(), albumID.String())
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return "", fmt.Errorf("failed to create directory %s: %w", dirPath, err)
	}

	// Construct the file path (using photoID as the filename or appending .jpg/.png)
	// We'll use photoID.String() as the filename.
	filePath := filepath.Join(dirPath, photoID.String())

	// Create the file
	file, err := os.Create(filePath)
	if err != nil {
		return "", fmt.Errorf("failed to create file %s: %w", filePath, err)
	}
	defer file.Close()

	// Write the content
	if _, err := io.Copy(file, content); err != nil {
		return "", fmt.Errorf("failed to write content to %s: %w", filePath, err)
	}

	return filePath, nil
}

// GetPath returns the path for a given set of IDs.
func (m *FileSystemManager) GetPath(userID, albumID, photoID uuid.UUID) string {
	return filepath.Join(m.BasePath, userID.String(), albumID.String(), photoID.String())
}

// SafePath resolves a stored absolute file path and verifies it stays within
// the manager's base directory (defends against path traversal via a tampered
// file_path). It returns the cleaned absolute path, or an error.
func (m *FileSystemManager) SafePath(storedPath string) (string, error) {
	return m.canonicalizePath(storedPath)
}

// Resolve returns the on-disk path for a stored file_path. If the path is
// absolute and under LibraryRoot it is treated as an in-place (read-only) library
// reference and returned directly; otherwise it falls back to SafePath for
// photos copied into the storage base. Traversal is still rejected in both
// cases (the library path is cleaned and prefix-checked).
// AddLibraryRoot registers an additional allowed read-only library folder root.
func (m *FileSystemManager) AddLibraryRoot(dir string) {
	if m == nil || strings.TrimSpace(dir) == "" {
		return
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return
	}
	clean := filepath.Clean(abs)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.extraLibraryRoots {
		if existing == clean {
			return
		}
	}
	m.extraLibraryRoots = append(m.extraLibraryRoots, clean)
}

func (m *FileSystemManager) allowedRoots() []string {
	var roots []string
	if m.LibraryRoot != "" {
		roots = append(roots, filepath.Clean(m.LibraryRoot))
	}
	m.mu.RLock()
	roots = append(roots, m.extraLibraryRoots...)
	m.mu.RUnlock()
	return roots
}

func (m *FileSystemManager) Resolve(storedPath string) (string, error) {
	roots := m.allowedRoots()
	if len(roots) > 0 {
		abs, err := filepath.Abs(storedPath)
		if err != nil {
			return "", fmt.Errorf("resolve path: %w", err)
		}
		clean := filepath.Clean(abs)
		if evalPath, evalErr := filepath.EvalSymlinks(clean); evalErr == nil {
			clean = evalPath
		}
		for _, lib := range roots {
			evalLib := lib
			if el, err := filepath.EvalSymlinks(lib); err == nil {
				evalLib = el
			}
			if clean == evalLib || strings.HasPrefix(clean, evalLib+string(os.PathSeparator)) {
				return clean, nil
			}
		}
	}
	return m.canonicalizePath(storedPath)
}

// IsLibraryPath reports whether path is inside any configured read-only library mount.
func (m *FileSystemManager) IsLibraryPath(path string) bool {
	roots := m.allowedRoots()
	if len(roots) == 0 {
		return false
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	clean := filepath.Clean(abs)
	for _, lib := range roots {
		if clean == lib || strings.HasPrefix(clean, lib+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

// DeletePhoto deletes a photo file from the filesystem.
func (m *FileSystemManager) DeletePhoto(path string) error {
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("failed to delete file %s: %w", path, err)
	}
	return nil
}

// SaveVideo persists rendered MP4 bytes under BasePath/userID/videos/videoID.mp4.
func (m *FileSystemManager) SaveVideo(userID, videoID uuid.UUID, content []byte) (string, error) {
	dirPath := filepath.Join(m.BasePath, userID.String(), "videos")
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return "", fmt.Errorf("create videos dir: %w", err)
	}
	filePath := filepath.Join(dirPath, videoID.String()+".mp4")
	tmpPath := filePath + ".tmp"
	if err := os.WriteFile(tmpPath, content, 0644); err != nil {
		return "", fmt.Errorf("write video temp file: %w", err)
	}
	if err := os.Rename(tmpPath, filePath); err != nil {
		os.Remove(tmpPath)
		return "", fmt.Errorf("finalize video file: %w", err)
	}
	return filePath, nil
}

// DeleteVideo removes a rendered video file (best-effort if already missing).
func (m *FileSystemManager) DeleteVideo(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// canonicalizePath resolves a path against the manager's base path and
// rejects any path that would escape the base directory (path traversal).
// It returns the cleaned absolute path, or an error if the result escapes
// the base path or the input is not absolute/rooted safely.
func (m *FileSystemManager) canonicalizePath(p string) (string, error) {
	// Resolve to an absolute, cleaned path.
	absPath, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("failed to resolve path: %w", err)
	}
	cleanPath := filepath.Clean(absPath)

	// Compute the absolute, cleaned base path for comparison.
	baseAbs, err := filepath.Abs(m.BasePath)
	if err != nil {
		return "", fmt.Errorf("failed to resolve base path: %w", err)
	}
	baseClean := filepath.Clean(baseAbs)

	// Reject paths (including symlinks) that are not within the base directory.
	if evalPath, err := filepath.EvalSymlinks(cleanPath); err == nil {
		cleanPath = evalPath
	}
	if evalBase, err := filepath.EvalSymlinks(baseClean); err == nil {
		baseClean = evalBase
	}
	rel, err := filepath.Rel(baseClean, cleanPath)
	if err != nil {
		return "", fmt.Errorf("path traversal attempt detected: %w", err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path traversal attempt detected: %s escapes base path", p)
	}
	return cleanPath, nil
}
