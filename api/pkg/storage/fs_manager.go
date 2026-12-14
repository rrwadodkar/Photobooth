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
	BasePath  string
	CachePath string // Optional separate root for thumbnails, face crops & rendered videos (defaults to BasePath)

	// LibraryRoot is an optional read-only directory (e.g. a mounted photo
	// folder) whose absolute paths are referenced in place rather than copied
	// into the storage base. When set, Resolve() allows paths under it.
	LibraryRoot string

	mu                sync.RWMutex
	extraLibraryRoots []string

	inFlightMu sync.Mutex
	inFlight   map[string]int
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

func (m *FileSystemManager) cacheRoot() string {
	if strings.TrimSpace(m.CachePath) != "" {
		return m.CachePath
	}
	return m.BasePath
}

// UploadTempPath returns the staging path in CachePath for a resumable chunked upload.
func (m *FileSystemManager) UploadTempPath(uploadID uuid.UUID) string {
	return filepath.Join(m.cacheRoot(), "uploads", uploadID.String()+".part")
}

// sanitizeSegment strips path separators, control characters, and Windows-unsafe filename symbols.
func sanitizeSegment(raw string, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 32 || r == 127:
			continue
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	clean := strings.Trim(strings.TrimSpace(b.String()), ".")
	if clean == "" || clean == "." || clean == ".." {
		return fallback
	}
	return clean
}

func (m *FileSystemManager) beginInFlight(path string) {
	clean := filepath.Clean(path)
	m.inFlightMu.Lock()
	if m.inFlight == nil {
		m.inFlight = map[string]int{}
	}
	m.inFlight[clean]++
	m.inFlightMu.Unlock()
}

func (m *FileSystemManager) endInFlight(path string) {
	clean := filepath.Clean(path)
	m.inFlightMu.Lock()
	if m.inFlight != nil {
		if n := m.inFlight[clean]; n <= 1 {
			delete(m.inFlight, clean)
		} else {
			m.inFlight[clean] = n - 1
		}
	}
	m.inFlightMu.Unlock()
}

// IsInFlight reports whether path is currently being written or persisted by
// an active upload or edit operation before its DB record is committed.
func (m *FileSystemManager) IsInFlight(path string) bool {
	clean := filepath.Clean(path)
	m.inFlightMu.Lock()
	defer m.inFlightMu.Unlock()
	return m.inFlight[clean] > 0
}

// SaveNamedPhoto saves a photo under BasePath/<albumFolder>/<filename><ext> so
// uploaded photos appear as normal readable image files in the host filesystem.
func (m *FileSystemManager) SaveNamedPhoto(albumName, origFilename, ext string, photoID uuid.UUID, content io.Reader) (string, error) {
	filePath, release, err := m.saveNamedPhotoTracked(albumName, origFilename, ext, photoID, content)
	if release != nil {
		release()
	}
	return filePath, err
}

func (m *FileSystemManager) saveNamedPhotoTracked(albumName, origFilename, ext string, photoID uuid.UUID, content io.Reader) (string, func(), error) {
	if ext == "" {
		ext = ".jpg"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	safeAlbum := sanitizeSegment(albumName, "Uploads")
	dirPath := filepath.Join(m.BasePath, safeAlbum)
	if err := os.MkdirAll(dirPath, 0755); err != nil {
		return "", nil, fmt.Errorf("failed to create directory %s: %w", dirPath, err)
	}

	base := ""
	if origFilename != "" {
		rawBase := filepath.Base(strings.ReplaceAll(origFilename, "\\", "/"))
		rawStem := strings.TrimSuffix(rawBase, filepath.Ext(rawBase))
		base = sanitizeSegment(rawStem, "")
	}
	if base == "" {
		base = "photo_" + photoID.String()[:8]
	}

	// Mark the target path in-flight BEFORE opening O_CREATE|O_EXCL so the
	// background library scanner never indexes a newly created file during the
	// EXIF / thumbnail / DB-insert window when sharing the same host folder.
	filePath := filepath.Join(dirPath, base+ext)
	m.beginInFlight(filePath)
	file, err := os.OpenFile(filePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil && os.IsExist(err) {
		m.endInFlight(filePath)
		filePath = filepath.Join(dirPath, base+"_"+photoID.String()[:8]+ext)
		m.beginInFlight(filePath)
		file, err = os.OpenFile(filePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	}
	if err != nil {
		m.endInFlight(filePath)
		return "", nil, fmt.Errorf("failed to create file %s: %w", filePath, err)
	}

	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			m.endInFlight(filePath)
		})
	}

	_, copyErr := io.Copy(file, content)
	closeErr := file.Close()
	if copyErr != nil {
		_ = os.Remove(filePath)
		release()
		return "", nil, fmt.Errorf("failed to write content to %s: %w", filePath, copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(filePath)
		release()
		return "", nil, fmt.Errorf("failed to close %s: %w", filePath, closeErr)
	}
	return filePath, release, nil
}

// IsManagedStoragePath reports whether p resides inside BasePath (writable uploaded storage).
func (m *FileSystemManager) IsManagedStoragePath(p string) bool {
	if m == nil || strings.TrimSpace(m.BasePath) == "" || strings.TrimSpace(p) == "" {
		return false
	}
	_, err := m.SafePath(p)
	return err == nil
}

// MoveManagedFileTracked renames a writable file inside BasePath into
// BasePath/<destAlbumTitle>/<filename>, keeping the destination path marked
// in-flight until release() is invoked after updating the database.
func (m *FileSystemManager) MoveManagedFileTracked(srcPath, destAlbumTitle string, photoID uuid.UUID) (string, func(), error) {
	cleanSrc, err := m.SafePath(srcPath)
	if err != nil {
		return "", nil, err
	}
	safeAlbum := sanitizeSegment(destAlbumTitle, "Uploads")
	destDir := filepath.Join(m.BasePath, safeAlbum)
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", nil, fmt.Errorf("create target folder %s: %w", destDir, err)
	}
	base := filepath.Base(cleanSrc)
	destPath := filepath.Clean(filepath.Join(destDir, base))
	if destPath == cleanSrc {
		return destPath, func() {}, nil
	}
	if _, statErr := os.Stat(destPath); statErr == nil {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		destPath = filepath.Clean(filepath.Join(destDir, stem+"_"+photoID.String()[:8]+ext))
	}
	m.beginInFlight(destPath)
	if err := os.Rename(cleanSrc, destPath); err != nil {
		m.endInFlight(destPath)
		return "", nil, fmt.Errorf("move file %s -> %s: %w", cleanSrc, destPath, err)
	}
	oldDir := filepath.Dir(cleanSrc)
	if cleanBase := filepath.Clean(m.BasePath); oldDir != cleanBase {
		_ = os.Remove(oldDir) // removes old album folder only if now empty
	}
	var releaseOnce sync.Once
	release := func() {
		releaseOnce.Do(func() {
			m.endInFlight(destPath)
		})
	}
	return destPath, release, nil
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

// SaveVideo persists rendered MP4 bytes under cacheRoot/videos/userID/videoID.mp4.
func (m *FileSystemManager) SaveVideo(userID, videoID uuid.UUID, content []byte) (string, error) {
	dirPath := filepath.Join(m.cacheRoot(), "videos", userID.String())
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

	// Compute allowed writable roots (BasePath and optional CachePath).
	allowed := []string{m.BasePath}
	if strings.TrimSpace(m.CachePath) != "" && filepath.Clean(m.CachePath) != filepath.Clean(m.BasePath) {
		allowed = append(allowed, m.CachePath)
	}
	if evalPath, err := filepath.EvalSymlinks(cleanPath); err == nil {
		cleanPath = evalPath
	}
	for _, root := range allowed {
		baseAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		baseClean := filepath.Clean(baseAbs)
		if evalBase, err := filepath.EvalSymlinks(baseClean); err == nil {
			baseClean = evalBase
		}
		rel, err := filepath.Rel(baseClean, cleanPath)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return cleanPath, nil
		}
	}
	return "", fmt.Errorf("path traversal attempt detected: %s escapes base path", p)
}
