package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"
)

// DuplicateItem describes one active photo or video participating in an exact hash duplicate group.
type DuplicateItem struct {
	PhotoID    uuid.UUID  `json:"photo_id"`
	AlbumID    *uuid.UUID `json:"album_id,omitempty"`
	AlbumTitle string     `json:"album_title,omitempty"`
	Filename   string     `json:"filename"`
	FilePath   string     `json:"file_path"`
	MediaType  string     `json:"media_type"`
	IsFavorite bool       `json:"is_favorite"`
	CreatedAt  time.Time  `json:"created_at"`
	ThumbURL   string     `json:"thumb_url"`
}

// DuplicateGroup represents 2+ active files with identical SHA-256 content.
type DuplicateGroup struct {
	FileHash   string          `json:"file_hash"`
	Keep       DuplicateItem   `json:"keep"`
	Duplicates []DuplicateItem `json:"duplicates"`
}

// DuplicateScanReport summarizes exact-hash duplicates across a user's library.
type DuplicateScanReport struct {
	TotalPhotosScanned int              `json:"total_photos_scanned"`
	DuplicateGroups    int              `json:"duplicate_groups"`
	RedundantCount     int              `json:"redundant_count"`
	Groups             []DuplicateGroup `json:"groups"`
}

// OrganizeRequest configures how Auto-Organize groups and migrates photos into new albums.
type OrganizeRequest struct {
	Mode             string     `json:"mode"`                         // "place", "month", or "place_month"
	SourceAlbumID    *uuid.UUID `json:"source_album_id,omitempty"`    // optional: scope migration to one source album
	MoveFiles        *bool      `json:"move_files,omitempty"`         // default true: move /data/storage files into target folders
	PruneEmptyAlbums bool       `json:"prune_empty_albums,omitempty"` // remove empty source albums after migration
}

// OrganizeAlbumStat describes one destination album created or updated by Auto-Organize.
type OrganizeAlbumStat struct {
	AlbumID       uuid.UUID `json:"album_id,omitempty"`
	Title         string    `json:"title"`
	Created       bool      `json:"created"`
	MigratedCount int       `json:"migrated_count"`
}

// OrganizeResult summarizes a preview or completed Auto-Organize migration.
type OrganizeResult struct {
	Mode           string              `json:"mode"`
	DryRun         bool                `json:"dry_run"`
	AlbumsCreated  int                 `json:"albums_created"`
	Albums         []OrganizeAlbumStat `json:"albums"`
	PhotosMigrated int                 `json:"photos_migrated"`
	FilesMoved     int                 `json:"files_moved"`
	Skipped        int                 `json:"skipped"`
	PrunedAlbums   int                 `json:"pruned_albums"`
}

// OrganizeService provides library-wide duplicate detection/cleanup and automated
// album creation & photo migration by Place or Timeline (Months).
type OrganizeService struct {
	repo     repository.Repository
	fs       *storage.FileSystemManager
	photoSvc *PhotoService
}

func NewOrganizeService(repo repository.Repository, fs *storage.FileSystemManager, photoSvc *PhotoService) *OrganizeService {
	return &OrganizeService{repo: repo, fs: fs, photoSvc: photoSvc}
}

func (s *OrganizeService) albumTitleMap(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]string, map[string]*domain.Album, error) {
	albums, err := s.repo.GetAlbumsByUserID(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[uuid.UUID]string, len(albums))
	byLowerTitle := make(map[string]*domain.Album, len(albums))
	for _, a := range albums {
		if a == nil {
			continue
		}
		byID[a.ID] = a.Title
		key := strings.ToLower(strings.TrimSpace(a.Title))
		if _, exists := byLowerTitle[key]; !exists {
			byLowerTitle[key] = a
		}
	}
	return byID, byLowerTitle, nil
}

// ScanDuplicates finds groups of active user photos/videos with identical SHA-256 content hashes.
func (s *OrganizeService) ScanDuplicates(ctx context.Context, userID uuid.UUID) (*DuplicateScanReport, error) {
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	albumTitles, _, err := s.albumTitleMap(ctx, userID)
	if err != nil {
		return nil, err
	}

	byHash := make(map[string][]*domain.Photo)
	scanned := 0
	for _, p := range photos {
		if p == nil || p.DeletedAt != nil {
			continue
		}
		scanned++
		hash := strings.TrimSpace(p.FileHash)
		if hash == "" && s.fs != nil {
			if abs, rerr := s.fs.Resolve(p.FilePath); rerr == nil {
				if info, serr := os.Stat(abs); serr == nil && !info.IsDir() {
					if computed, herr := storage.HashFile(abs); herr == nil {
						hash = computed
					}
				}
			}
		}
		if hash == "" {
			continue
		}
		byHash[hash] = append(byHash[hash], p)
	}

	var hashes []string
	for h, grp := range byHash {
		if len(grp) >= 2 {
			hashes = append(hashes, h)
		}
	}
	sort.Strings(hashes)

	toItem := func(p *domain.Photo) DuplicateItem {
		albTitle := ""
		if p.AlbumID != nil {
			albTitle = albumTitles[*p.AlbumID]
		}
		mediaType := "image"
		if isVideoPhoto(p) || storage.IsVideoExt(p.FilePath) {
			mediaType = "video"
		}
		return DuplicateItem{
			PhotoID:    p.ID,
			AlbumID:    p.AlbumID,
			AlbumTitle: albTitle,
			Filename:   filepath.Base(p.FilePath),
			FilePath:   p.FilePath,
			MediaType:  mediaType,
			IsFavorite: p.IsFavorite,
			CreatedAt:  p.CreatedAt,
			ThumbURL:   "/api/v1/photos/" + p.ID.String() + "?size=thumb",
		}
	}

	groups := make([]DuplicateGroup, 0, len(hashes))
	redundantCount := 0
	for _, h := range hashes {
		grp := byHash[h]
		sort.Slice(grp, func(i, j int) bool {
			a, b := grp[i], grp[j]
			if a.IsFavorite != b.IsFavorite {
				return a.IsFavorite
			}
			// Prefer uploaded/managed /data/storage files or richer albums over legacy "Scans"
			aManaged := s.fs != nil && s.fs.IsManagedStoragePath(a.FilePath)
			bManaged := s.fs != nil && s.fs.IsManagedStoragePath(b.FilePath)
			if aManaged != bManaged {
				return aManaged
			}
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID.String() < b.ID.String()
		})

		dups := make([]DuplicateItem, 0, len(grp)-1)
		for _, d := range grp[1:] {
			dups = append(dups, toItem(d))
		}
		redundantCount += len(dups)
		groups = append(groups, DuplicateGroup{
			FileHash:   h,
			Keep:       toItem(grp[0]),
			Duplicates: dups,
		})
	}

	return &DuplicateScanReport{
		TotalPhotosScanned: scanned,
		DuplicateGroups:    len(groups),
		RedundantCount:     redundantCount,
		Groups:             groups,
	}, nil
}

// TrashDuplicates moves selected duplicate IDs (or every redundant copy across all
// detected duplicate groups when photoIDs is empty, always preserving each keeper) to Trash.
func (s *OrganizeService) TrashDuplicates(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID) (int, error) {
	var targetIDs []uuid.UUID
	if len(photoIDs) > 0 {
		// Safety guard: make sure caller isn't accidentally trashing every copy in a group?
		// Specific selected IDs go to Trash (reversible soft-delete).
		targetIDs = photoIDs
	} else {
		report, err := s.ScanDuplicates(ctx, userID)
		if err != nil {
			return 0, err
		}
		for _, g := range report.Groups {
			for _, d := range g.Duplicates {
				targetIDs = append(targetIDs, d.PhotoID)
			}
		}
	}
	trashed := 0
	for _, id := range targetIDs {
		var err error
		if s.photoSvc != nil {
			err = s.photoSvc.DeletePhoto(ctx, id, userID, false)
		} else {
			err = s.repo.SoftDeletePhoto(ctx, id, userID)
		}
		if err == nil {
			trashed++
		}
	}
	return trashed, nil
}

var coordOnlyRe = regexp.MustCompile(`^\s*-?\d+(?:\.\d+)?\s*,\s*-?\d+(?:\.\d+)?\s*$`)

func extractCleanPlace(meta map[string]interface{}) string {
	if meta == nil {
		return ""
	}
	candidates := []string{}
	if loc, ok := meta["location"].(map[string]interface{}); ok {
		if addr, ok := loc["address"].(string); ok {
			candidates = append(candidates, addr)
		}
	}
	for _, key := range []string{"place", "location_name"} {
		if v, ok := meta[key].(string); ok {
			candidates = append(candidates, v)
		}
	}
	for _, raw := range candidates {
		s := strings.TrimSpace(raw)
		if s == "" || coordOnlyRe.MatchString(s) {
			continue
		}
		parts := strings.Split(s, ",")
		var clean []string
		for _, p := range parts {
			t := strings.TrimSpace(p)
			if t != "" {
				clean = append(clean, t)
			}
			if len(clean) == 2 {
				break
			}
		}
		if len(clean) > 0 {
			title := strings.Join(clean, ", ")
			if len(title) > 64 {
				title = strings.TrimSpace(title[:64])
			}
			return title
		}
	}
	return ""
}

func extractPhotoTime(ph *domain.Photo) time.Time {
	if ph != nil && ph.Metadata != nil {
		if raw, ok := ph.Metadata["taken_at"].(string); ok && strings.TrimSpace(raw) != "" {
			for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
				if t, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
					return t
				}
			}
		}
	}
	if ph != nil && !ph.CreatedAt.IsZero() {
		return ph.CreatedAt
	}
	return time.Now()
}

func targetAlbumTitleForMode(ph *domain.Photo, mode string) string {
	place := extractCleanPlace(ph.Metadata)
	month := extractPhotoTime(ph).Format("January 2006")
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "place":
		return place
	case "month", "timeline":
		return month
	case "place_month":
		if place != "" {
			return place + " · " + month
		}
		return month
	default:
		return ""
	}
}

// PreviewOrganize reports which albums would be created/reused and how many photos would migrate.
func (s *OrganizeService) PreviewOrganize(ctx context.Context, userID uuid.UUID, req OrganizeRequest) (*OrganizeResult, error) {
	return s.executeOrganize(ctx, userID, req, true)
}

// RunOrganize creates missing destination albums (by Place, Timeline Month, or both)
// and migrates matching photos (plus writable /data/storage files on disk when MoveFiles is enabled).
func (s *OrganizeService) RunOrganize(ctx context.Context, userID uuid.UUID, req OrganizeRequest) (*OrganizeResult, error) {
	return s.executeOrganize(ctx, userID, req, false)
}

func (s *OrganizeService) executeOrganize(ctx context.Context, userID uuid.UUID, req OrganizeRequest, dryRun bool) (*OrganizeResult, error) {
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "place", "month", "timeline", "place_month":
	default:
		return nil, fmt.Errorf("invalid organize mode %q (choose place, month, or place_month)", req.Mode)
	}
	moveFiles := true
	if req.MoveFiles != nil {
		moveFiles = *req.MoveFiles
	}

	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	albumTitlesByID, albumsByLower, err := s.albumTitleMap(ctx, userID)
	if err != nil {
		return nil, err
	}

	type bucket struct {
		title  string
		photos []*domain.Photo
	}
	grouped := map[string]*bucket{}
	var order []string
	skipped := 0
	touchedSourceAlbums := map[uuid.UUID]bool{}

	for _, ph := range photos {
		if ph == nil || ph.DeletedAt != nil {
			continue
		}
		if req.SourceAlbumID != nil && *req.SourceAlbumID != uuid.Nil {
			if ph.AlbumID == nil || *ph.AlbumID != *req.SourceAlbumID {
				continue
			}
		}

		targetTitle := targetAlbumTitleForMode(ph, mode)
		if targetTitle == "" {
			skipped++
			continue
		}

		// Already in the right album (and if file move isn't needed or file is already in that storage folder), skip.
		curTitle := ""
		if ph.AlbumID != nil {
			curTitle = albumTitlesByID[*ph.AlbumID]
		}
		alreadyInAlbum := strings.EqualFold(strings.TrimSpace(curTitle), targetTitle)
		needsFileMove := moveFiles && s.fs != nil && s.fs.IsManagedStoragePath(ph.FilePath) &&
			!strings.EqualFold(filepath.Base(filepath.Dir(filepath.Clean(ph.FilePath))), targetTitle)
		if alreadyInAlbum && !needsFileMove {
			skipped++
			continue
		}

		if ph.AlbumID != nil && *ph.AlbumID != uuid.Nil {
			touchedSourceAlbums[*ph.AlbumID] = true
		}

		key := strings.ToLower(targetTitle)
		b, ok := grouped[key]
		if !ok {
			b = &bucket{title: targetTitle}
			grouped[key] = b
			order = append(order, key)
		}
		b.photos = append(b.photos, ph)
	}

	sort.Slice(order, func(i, j int) bool { return grouped[order[i]].title < grouped[order[j]].title })

	res := &OrganizeResult{
		Mode:    mode,
		DryRun:  dryRun,
		Skipped: skipped,
	}

	for _, key := range order {
		b := grouped[key]
		destAlb := albumsByLower[key]
		created := destAlb == nil
		if created {
			res.AlbumsCreated++
		}

		var destAlbumID uuid.UUID
		if !dryRun {
			if created {
				now := time.Now()
				newAlb := &domain.Album{
					ID:          uuid.New(),
					UserID:      userID,
					Title:       b.title,
					Description: fmt.Sprintf("Auto-organized by %s", mode),
					CreatedAt:   now,
					UpdatedAt:   now,
				}
				if err := s.repo.CreateAlbum(ctx, newAlb); err != nil {
					return nil, fmt.Errorf("create album %q: %w", b.title, err)
				}
				destAlb = newAlb
				albumsByLower[key] = newAlb
			}
			destAlbumID = destAlb.ID

			var dbMoveIDs []uuid.UUID
			for _, ph := range b.photos {
				if moveFiles && s.fs != nil && s.fs.IsManagedStoragePath(ph.FilePath) {
					newPath, release, merr := s.fs.MoveManagedFileTracked(ph.FilePath, b.title, ph.ID)
					if merr == nil {
						if newPath != ph.FilePath {
							if uerr := s.repo.UpdatePhotoFile(ctx, ph.ID, userID, newPath, ph.FileHash, ph.Metadata, time.Now()); uerr == nil {
								res.FilesMoved++
							}
						}
						release()
					}
				}
				if ph.AlbumID == nil || *ph.AlbumID != destAlbumID {
					dbMoveIDs = append(dbMoveIDs, ph.ID)
				}
			}
			if len(dbMoveIDs) > 0 {
				if err := s.repo.MovePhotosToAlbum(ctx, userID, dbMoveIDs, destAlbumID); err != nil {
					return nil, err
				}
			}
		} else {
			if destAlb != nil {
				destAlbumID = destAlb.ID
			}
			for _, ph := range b.photos {
				if moveFiles && s.fs != nil && s.fs.IsManagedStoragePath(ph.FilePath) {
					res.FilesMoved++
				}
			}
		}

		res.PhotosMigrated += len(b.photos)
		res.Albums = append(res.Albums, OrganizeAlbumStat{
			AlbumID:       destAlbumID,
			Title:         b.title,
			Created:       created,
			MigratedCount: len(b.photos),
		})
	}

	if !dryRun && req.PruneEmptyAlbums {
		for srcID := range touchedSourceAlbums {
			// Do not delete a destination album we just filled.
			if albTitle := albumTitlesByID[srcID]; albTitle != "" {
				if _, isDest := grouped[strings.ToLower(albTitle)]; isDest {
					continue
				}
			}
			rem, rerr := s.repo.GetPhotosByAlbumID(ctx, srcID)
			if rerr == nil && len(rem) == 0 {
				if derr := s.repo.DeleteAlbum(ctx, srcID, userID); derr == nil {
					res.PrunedAlbums++
				}
			}
		}
	}

	return res, nil
}

// --- Trips (Date-range Album Auto-Creation & Photo Migration) ---

// TripRequest defines a trip by date range and optional custom album title.
type TripRequest struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	StartDate   string `json:"start_date"` // YYYY-MM-DD
	EndDate     string `json:"end_date"`   // YYYY-MM-DD (defaults to start_date)
	MoveFiles   *bool  `json:"move_files,omitempty"`
}

// TripPreview summarizes how many library items match a candidate trip date window.
type TripPreview struct {
	Title         string `json:"title"`
	StartDate     string `json:"start_date"`
	EndDate       string `json:"end_date"`
	MatchingCount int    `json:"matching_count"`
}

// TripSyncResult summarizes creating or re-syncing a trip album.
type TripSyncResult struct {
	Trip           *domain.Trip  `json:"trip"`
	Album          *domain.Album `json:"album"`
	PhotosMigrated int           `json:"photos_migrated"`
	FilesMoved     int           `json:"files_moved"`
}

func parseTripDates(startRaw, endRaw string) (string, string, error) {
	sRaw := strings.TrimSpace(startRaw)
	if sRaw == "" {
		return "", "", fmt.Errorf("start_date is required (YYYY-MM-DD)")
	}
	st, err := time.Parse("2006-01-02", sRaw)
	if err != nil {
		return "", "", fmt.Errorf("invalid start_date %q (expected YYYY-MM-DD)", startRaw)
	}
	eRaw := strings.TrimSpace(endRaw)
	if eRaw == "" {
		eRaw = sRaw
	}
	et, err := time.Parse("2006-01-02", eRaw)
	if err != nil {
		return "", "", fmt.Errorf("invalid end_date %q (expected YYYY-MM-DD)", endRaw)
	}
	if et.Before(st) {
		return "", "", fmt.Errorf("end_date (%s) must be on or after start_date (%s)", eRaw, sRaw)
	}
	return st.Format("2006-01-02"), et.Format("2006-01-02"), nil
}

func defaultTripTitle(startStr, endStr string) string {
	st, _ := time.Parse("2006-01-02", startStr)
	et, _ := time.Parse("2006-01-02", endStr)
	if startStr == endStr {
		return "Trip · " + st.Format("Jan 2, 2006")
	}
	if st.Year() == et.Year() && st.Month() == et.Month() {
		return fmt.Sprintf("Trip · %s %d–%d, %d", st.Format("Jan"), st.Day(), et.Day(), st.Year())
	}
	return fmt.Sprintf("Trip · %s – %s", st.Format("Jan 2, 2006"), et.Format("Jan 2, 2006"))
}

func (s *OrganizeService) matchingTripPhotos(ctx context.Context, userID uuid.UUID, startDate, endDate string) ([]*domain.Photo, error) {
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	var matched []*domain.Photo
	for _, ph := range photos {
		if ph == nil || ph.DeletedAt != nil {
			continue
		}
		d := extractPhotoTime(ph).Format("2006-01-02")
		if d >= startDate && d <= endDate {
			matched = append(matched, ph)
		}
	}
	return matched, nil
}

func (s *OrganizeService) migratePhotosToAlbum(ctx context.Context, userID uuid.UUID, destAlbum *domain.Album, photos []*domain.Photo, moveFiles bool) (int, int, error) {
	var dbMoveIDs []uuid.UUID
	filesMoved := 0
	for _, ph := range photos {
		if moveFiles && s.fs != nil && s.fs.IsManagedStoragePath(ph.FilePath) {
			newPath, release, merr := s.fs.MoveManagedFileTracked(ph.FilePath, destAlbum.Title, ph.ID)
			if merr == nil {
				if newPath != ph.FilePath {
					if uerr := s.repo.UpdatePhotoFile(ctx, ph.ID, userID, newPath, ph.FileHash, ph.Metadata, time.Now()); uerr == nil {
						filesMoved++
					}
				}
				release()
			}
		}
		if ph.AlbumID == nil || *ph.AlbumID != destAlbum.ID {
			dbMoveIDs = append(dbMoveIDs, ph.ID)
		}
	}
	if len(dbMoveIDs) > 0 {
		if err := s.repo.MovePhotosToAlbum(ctx, userID, dbMoveIDs, destAlbum.ID); err != nil {
			return 0, filesMoved, err
		}
	}
	return len(dbMoveIDs), filesMoved, nil
}

// PreviewTrip counts how many photos/videos fall in [start_date, end_date].
func (s *OrganizeService) PreviewTrip(ctx context.Context, userID uuid.UUID, req TripRequest) (*TripPreview, error) {
	startStr, endStr, err := parseTripDates(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = defaultTripTitle(startStr, endStr)
	}
	matched, err := s.matchingTripPhotos(ctx, userID, startStr, endStr)
	if err != nil {
		return nil, err
	}
	return &TripPreview{
		Title:         title,
		StartDate:     startStr,
		EndDate:       endStr,
		MatchingCount: len(matched),
	}, nil
}

// CreateTrip creates (or reuses) a trip album, migrates all photos taken during the
// trip date range into it, and saves the trip definition.
func (s *OrganizeService) CreateTrip(ctx context.Context, userID uuid.UUID, req TripRequest) (*TripSyncResult, error) {
	startStr, endStr, err := parseTripDates(req.StartDate, req.EndDate)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = defaultTripTitle(startStr, endStr)
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = fmt.Sprintf("Trip photos from %s to %s", startStr, endStr)
	}
	moveFiles := true
	if req.MoveFiles != nil {
		moveFiles = *req.MoveFiles
	}

	_, albumsByLower, err := s.albumTitleMap(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	destAlbum := albumsByLower[strings.ToLower(title)]
	if destAlbum == nil {
		destAlbum = &domain.Album{
			ID:          uuid.New(),
			UserID:      userID,
			Title:       title,
			Description: desc,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateAlbum(ctx, destAlbum); err != nil {
			return nil, fmt.Errorf("create trip album: %w", err)
		}
	}

	matched, err := s.matchingTripPhotos(ctx, userID, startStr, endStr)
	if err != nil {
		return nil, err
	}
	migrated, filesMoved, err := s.migratePhotosToAlbum(ctx, userID, destAlbum, matched, moveFiles)
	if err != nil {
		return nil, err
	}

	trip := &domain.Trip{
		ID:          uuid.New(),
		UserID:      userID,
		Title:       title,
		Description: desc,
		StartDate:   startStr,
		EndDate:     endStr,
		AlbumID:     &destAlbum.ID,
		PhotoCount:  len(matched),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if len(matched) > 0 {
		cov := matched[0].ID
		trip.CoverPhotoID = &cov
	}
	if err := s.repo.CreateTrip(ctx, trip); err != nil {
		return nil, err
	}
	return &TripSyncResult{
		Trip:           trip,
		Album:          destAlbum,
		PhotosMigrated: migrated,
		FilesMoved:     filesMoved,
	}, nil
}

// ListTrips returns all saved trips with live photo counts and covers.
func (s *OrganizeService) ListTrips(ctx context.Context, userID uuid.UUID) ([]*domain.Trip, error) {
	return s.repo.ListTrips(ctx, userID)
}

// SyncTrip re-evaluates the trip's date range and migrates any newly uploaded/scanned photos into its album.
func (s *OrganizeService) SyncTrip(ctx context.Context, userID, tripID uuid.UUID, moveFiles bool) (*TripSyncResult, error) {
	trip, err := s.repo.GetTrip(ctx, tripID, userID)
	if err != nil {
		return nil, err
	}
	var destAlbum *domain.Album
	if trip.AlbumID != nil && *trip.AlbumID != uuid.Nil {
		if alb, aerr := s.repo.GetAlbumByID(ctx, *trip.AlbumID); aerr == nil && alb.UserID == userID {
			destAlbum = alb
		}
	}
	if destAlbum == nil {
		now := time.Now()
		destAlbum = &domain.Album{
			ID:          uuid.New(),
			UserID:      userID,
			Title:       trip.Title,
			Description: trip.Description,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := s.repo.CreateAlbum(ctx, destAlbum); err != nil {
			return nil, err
		}
		_ = s.repo.UpdateTripAlbum(ctx, trip.ID, userID, &destAlbum.ID)
		trip.AlbumID = &destAlbum.ID
	}

	matched, err := s.matchingTripPhotos(ctx, userID, trip.StartDate, trip.EndDate)
	if err != nil {
		return nil, err
	}
	migrated, filesMoved, err := s.migratePhotosToAlbum(ctx, userID, destAlbum, matched, moveFiles)
	if err != nil {
		return nil, err
	}
	updated, err := s.repo.GetTrip(ctx, tripID, userID)
	if err == nil {
		trip = updated
	}
	return &TripSyncResult{
		Trip:           trip,
		Album:          destAlbum,
		PhotosMigrated: migrated,
		FilesMoved:     filesMoved,
	}, nil
}

// DeleteTrip removes a trip entry (optionally deleting the associated album while preserving photos).
func (s *OrganizeService) DeleteTrip(ctx context.Context, userID, tripID uuid.UUID, deleteAlbum bool) error {
	if deleteAlbum {
		if tr, err := s.repo.GetTrip(ctx, tripID, userID); err == nil && tr.AlbumID != nil {
			_ = s.repo.DeleteAlbum(ctx, *tr.AlbumID, userID)
		}
	}
	return s.repo.DeleteTrip(ctx, tripID, userID)
}
