package scanner

import (
	"context"
	"errors"
	"hash/fnv"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

func addWatchRecursive(w *fsnotify.Watcher, root string) {
	if w == nil || root == "" {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil || !d.IsDir() {
			return nil
		}
		base := d.Name()
		if path != root && strings.HasPrefix(base, ".") {
			return filepath.SkipDir
		}
		if werr := w.Add(path); werr != nil {
			log.Printf("[scanner] watch add %q: %v", path, werr)
		}
		return nil
	})
}

func isWatchRelevant(path string) bool {
	base := filepath.Base(path)
	if base == "" || strings.HasPrefix(base, ".") {
		return false
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext == "" {
		// Newly created or renamed directory (has no image extension).
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			return true
		}
		return false
	}
	return imageExts[ext]
}

// computeLibraryFingerprint builds a fast deterministic hash of every
// non-hidden directory (path + modtime) and image file (path + size + modtime)
// under root so container bind mounts on Windows/macOS still detect changes
// within WatchInterval even if host-to-guest inotify events are dropped.
func computeLibraryFingerprint(root string) uint64 {
	h := fnv.New64a()
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		name := d.Name()
		if path != root && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		isDir := d.IsDir()
		if !isDir && !imageExts[strings.ToLower(filepath.Ext(name))] {
			return nil
		}
		_, _ = h.Write([]byte(path))
		if info, ierr := d.Info(); ierr == nil {
			_, _ = h.Write([]byte{0})
			_, _ = h.Write([]byte(strconv.FormatInt(info.ModTime().UnixNano(), 36)))
			if !isDir {
				_, _ = h.Write([]byte{':'})
				_, _ = h.Write([]byte(strconv.FormatInt(info.Size(), 36)))
			}
		}
		_, _ = h.Write([]byte{'\n'})
		return nil
	})
	return h.Sum64()
}

// runWatchLoop watches LibraryRoot for newly added/updated folders and photos
// using fsnotify for instant notifications combined with a lightweight
// fingerprint check every cfg.WatchInterval and a full periodic fallback.
func (s *Scanner) runWatchLoop(ctx context.Context) {
	lastFP := computeLibraryFingerprint(s.cfg.LibraryRoot)

	var (
		watcher    *fsnotify.Watcher
		events     <-chan fsnotify.Event
		errs       <-chan error
		watchAddCh chan string
		watchWG    sync.WaitGroup
	)
	if w, err := fsnotify.NewWatcher(); err == nil {
		watcher = w
		addWatchRecursive(watcher, s.cfg.LibraryRoot)
		events = watcher.Events
		errs = watcher.Errors
		watchAddCh = make(chan string, 64)
		watchWG.Add(1)
		go func() {
			defer watchWG.Done()
			for dir := range watchAddCh {
				if ctx.Err() != nil {
					return
				}
				addWatchRecursive(watcher, dir)
			}
		}()
		defer func() {
			close(watchAddCh)
			watchWG.Wait()
			_ = watcher.Close()
		}()
		log.Printf("[scanner] file watcher active on %s (watch_interval=%s)", s.cfg.LibraryRoot, s.cfg.WatchInterval)
	} else {
		log.Printf("[scanner] fsnotify unavailable (%v); using %s polling watcher", err, s.cfg.WatchInterval)
	}

	watchTicker := time.NewTicker(s.cfg.WatchInterval)
	defer watchTicker.Stop()
	periodicTicker := time.NewTicker(s.cfg.Interval)
	defer periodicTicker.Stop()

	var debounceTimer *time.Timer
	var debounceC <-chan time.Time
	resetDebounce := func() {
		if debounceTimer == nil {
			debounceTimer = time.NewTimer(s.cfg.WatchDebounce)
			debounceC = debounceTimer.C
			return
		}
		if !debounceTimer.Stop() {
			select {
			case <-debounceTimer.C:
			default:
			}
		}
		debounceTimer.Reset(s.cfg.WatchDebounce)
	}

	triggerScan := func(reason string) {
		seen, indexed, err := s.runScan(ctx)
		if err != nil {
			if !errors.Is(err, ErrAlreadyScanning) {
				log.Printf("[scanner] %s scan failed: %v", reason, err)
			}
			return
		}
		lastFP = computeLibraryFingerprint(s.cfg.LibraryRoot)
		if indexed > 0 || reason == "periodic" {
			log.Printf("[scanner] %s scan complete: %d image(s) seen, %d newly indexed", reason, seen, indexed)
		}
	}

	for {
		select {
		case <-ctx.Done():
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			log.Println("[scanner] stopped")
			return

		case ev, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if ev.Has(fsnotify.Create) {
				if info, serr := os.Stat(ev.Name); serr == nil && info.IsDir() && !strings.HasPrefix(filepath.Base(ev.Name), ".") {
					if watchAddCh != nil {
						select {
						case watchAddCh <- ev.Name:
						default:
						}
					}
					resetDebounce()
					continue
				}
			}
			if (ev.Has(fsnotify.Create) || ev.Has(fsnotify.Write) || ev.Has(fsnotify.Rename)) && isWatchRelevant(ev.Name) {
				resetDebounce()
			}

		case werr, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if werr != nil {
				log.Printf("[scanner] watcher error: %v", werr)
			}

		case <-debounceC:
			debounceC = nil
			debounceTimer = nil
			triggerScan("watcher")

		case <-watchTicker.C:
			nextFP := computeLibraryFingerprint(s.cfg.LibraryRoot)
			if nextFP != lastFP {
				lastFP = nextFP
				triggerScan("watcher-poll")
			}

		case <-periodicTicker.C:
			triggerScan("periodic")
		}
	}
}
