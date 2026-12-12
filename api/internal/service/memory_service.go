package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/ai"
	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"
)

const (
	maxMemoryPhotos   = 18
	videoRenderLimit  = 4 * time.Minute
)

// CreateMemoryRequest configures a memory highlight video generation job.
type CreateMemoryRequest struct {
	Title           string      `json:"title"`
	Subtitle        string      `json:"subtitle"`
	Prompt          string      `json:"prompt"`
	Theme           string      `json:"theme"`
	SourceType      string      `json:"source_type"`
	SourceID        string      `json:"source_id"`
	PhotoIDs        []uuid.UUID `json:"photo_ids"`
	SecondsPerPhoto float64     `json:"seconds_per_photo"`
}

// MemoryService auto-curates memory suggestions from the user's library and
// renders highlight MP4 reels asynchronously via the AI worker.
type MemoryService struct {
	repo repository.Repository
	ai   *ai.Client
	fs   *storage.FileSystemManager
}

func NewMemoryService(repo repository.Repository, aiClient *ai.Client, fs *storage.FileSystemManager) *MemoryService {
	return &MemoryService{repo: repo, ai: aiClient, fs: fs}
}

// SuggestMemories inspects the user's photos, favorites, albums, people, and places
// to surface ready-to-render memory highlight reels (requires >= 2 photos per reel).
func (s *MemoryService) SuggestMemories(ctx context.Context, userID uuid.UUID) ([]domain.MemorySuggestion, error) {
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(photos) < 2 {
		return []domain.MemorySuggestion{}, nil
	}

	suggestions := make([]domain.MemorySuggestion, 0)

	// 1. Favorites reel
	var favs []*domain.Photo
	for _, p := range photos {
		if p.IsFavorite {
			favs = append(favs, p)
		}
	}
	if len(favs) >= 2 {
		suggestions = append(suggestions, buildSuggestion(
			"favorites",
			"Best of Favorites",
			fmt.Sprintf("%d favorite moments", len(favs)),
			"favorites",
			"",
			"warm",
			favs,
		))
	}

	// 2. Recent 30-day highlights (or latest photos)
	cutoff := time.Now().Add(-30 * 24 * time.Hour)
	var recent []*domain.Photo
	for _, p := range photos {
		if p.CreatedAt.After(cutoff) {
			recent = append(recent, p)
		}
	}
	if len(recent) < 2 {
		recent = photos
	}
	if len(recent) >= 2 {
		suggestions = append(suggestions, buildSuggestion(
			"recent",
			"Recent Highlights",
			fmt.Sprintf("%d recent memories", min(len(recent), maxMemoryPhotos)),
			"recent",
			"",
			"upbeat",
			reverseSlice(recent),
		))
	}

	// 3. Top places
	byPlace := map[string][]*domain.Photo{}
	for _, p := range photos {
		place := photoPlaceLabel(p)
		if place != "" {
			byPlace[place] = append(byPlace[place], p)
		}
	}
	type placeGroup struct {
		name   string
		photos []*domain.Photo
	}
	var placeGroups []placeGroup
	for name, list := range byPlace {
		if len(list) >= 2 {
			placeGroups = append(placeGroups, placeGroup{name: name, photos: list})
		}
	}
	sort.Slice(placeGroups, func(i, j int) bool {
		return len(placeGroups[i].photos) > len(placeGroups[j].photos)
	})
	for i := 0; i < len(placeGroups) && i < 3; i++ {
		pg := placeGroups[i]
		suggestions = append(suggestions, buildSuggestion(
			"place:"+pg.name,
			pg.name,
			fmt.Sprintf("%d photos from %s", len(pg.photos), pg.name),
			"place",
			pg.name,
			"cinematic",
			pg.photos,
		))
	}

	// 4. Albums
	if albums, err := s.repo.GetAlbumsByUserID(ctx, userID); err == nil {
		byAlbum := map[uuid.UUID][]*domain.Photo{}
		for _, p := range photos {
			if p.AlbumID != nil {
				byAlbum[*p.AlbumID] = append(byAlbum[*p.AlbumID], p)
			}
		}
		for _, alb := range albums {
			list := byAlbum[alb.ID]
			if len(list) >= 2 {
				suggestions = append(suggestions, buildSuggestion(
					"album:"+alb.ID.String(),
					alb.Title,
					fmt.Sprintf("%d moments in %s", len(list), alb.Title),
					"album",
					alb.ID.String(),
					"warm",
					list,
				))
			}
		}
	}

	// 5. Top people
	if people, err := s.repo.ListPeople(ctx, userID); err == nil {
		for _, person := range people {
			pPhotos, perr := s.repo.ListPhotosByPerson(ctx, person.ID, userID)
			if perr != nil || len(pPhotos) < 2 {
				continue
			}
			suggestions = append(suggestions, buildSuggestion(
				"person:"+person.ID.String(),
				"Moments with "+person.Name,
				fmt.Sprintf("%d photos featuring %s", len(pPhotos), person.Name),
				"person",
				person.ID.String(),
				"warm",
				pPhotos,
			))
		}
	}

	return suggestions, nil
}

func buildSuggestion(key, title, subtitle, srcType, srcID, theme string, photos []*domain.Photo) domain.MemorySuggestion {
	if len(photos) > maxMemoryPhotos {
		photos = photos[:maxMemoryPhotos]
	}
	ids := make([]uuid.UUID, 0, len(photos))
	for _, p := range photos {
		ids = append(ids, p.ID)
	}
	return domain.MemorySuggestion{
		Key:          key,
		Title:        title,
		Subtitle:     subtitle,
		SourceType:   srcType,
		SourceID:     srcID,
		PhotoCount:   len(ids),
		CoverPhotoID: ids[0],
		PhotoIDs:     ids,
		DefaultTheme: theme,
	}
}

func photoPlaceLabel(p *domain.Photo) string {
	if p == nil || p.Metadata == nil {
		return ""
	}
	if loc, ok := p.Metadata["location"].(map[string]interface{}); ok {
		if addr, ok := loc["address"].(string); ok && strings.TrimSpace(addr) != "" {
			return strings.TrimSpace(addr)
		}
	}
	if place, ok := p.Metadata["place"].(string); ok && strings.TrimSpace(place) != "" {
		return strings.TrimSpace(place)
	}
	return ""
}

func reverseSlice(in []*domain.Photo) []*domain.Photo {
	out := make([]*domain.Photo, len(in))
	for i := range in {
		out[i] = in[len(in)-1-i]
	}
	return out
}

// ListMemories returns all memory videos owned by userID with serving URLs attached.
func (s *MemoryService) ListMemories(ctx context.Context, userID uuid.UUID) ([]*domain.MemoryVideo, error) {
	list, err := s.repo.ListMemoryVideosByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, mv := range list {
		if mv.Status == "completed" {
			mv.VideoURL = "/api/v1/memories/" + mv.ID.String() + "/video"
		}
	}
	return list, nil
}

// GetMemory fetches a single memory video owned by userID.
func (s *MemoryService) GetMemory(ctx context.Context, id, userID uuid.UUID) (*domain.MemoryVideo, error) {
	mv, err := s.repo.GetMemoryVideoByID(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	if mv.Status == "completed" {
		mv.VideoURL = "/api/v1/memories/" + mv.ID.String() + "/video"
	}
	return mv, nil
}

// GenerateMemoryVideo resolves source photos, creates a memory_videos record, and renders MP4 asynchronously.
func (s *MemoryService) GenerateMemoryVideo(ctx context.Context, userID uuid.UUID, req CreateMemoryRequest) (*domain.MemoryVideo, error) {
	photos, defaultTitle, defaultSub, err := s.resolvePhotosForMemory(ctx, userID, req)
	if err != nil {
		return nil, err
	}
	if len(photos) == 0 {
		return nil, errors.New("at least 1 photo is required to generate a memory video")
	}
	if len(photos) > maxMemoryPhotos {
		photos = photos[:maxMemoryPhotos]
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = defaultTitle
	}
	if title == "" {
		title = "Memory Highlights"
	}
	subtitle := strings.TrimSpace(req.Subtitle)
	if subtitle == "" {
		subtitle = defaultSub
	}
	theme := strings.ToLower(strings.TrimSpace(req.Theme))
	if theme == "" && strings.TrimSpace(req.Prompt) != "" {
		theme = inferThemeFromPrompt(req.Prompt)
	}
	if theme != "warm" && theme != "cinematic" && theme != "upbeat" {
		theme = "warm"
	}
	srcType := strings.TrimSpace(req.SourceType)
	if srcType == "" {
		if strings.TrimSpace(req.Prompt) != "" {
			srcType = "prompt"
		} else {
			srcType = "custom"
		}
	}

	ids := make([]uuid.UUID, 0, len(photos))
	for _, p := range photos {
		ids = append(ids, p.ID)
	}
	coverID := ids[0]
	now := time.Now()
	mv := &domain.MemoryVideo{
		ID:           uuid.New(),
		UserID:       userID,
		Title:        title,
		Subtitle:     subtitle,
		Theme:        theme,
		SourceType:   srcType,
		SourceID:     req.SourceID,
		PhotoIDs:     ids,
		CoverPhotoID: &coverID,
		Status:       "rendering",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.repo.CreateMemoryVideo(ctx, mv); err != nil {
		return nil, err
	}

	go s.renderAsync(mv, photos, req.SecondsPerPhoto)
	return mv, nil
}

func (s *MemoryService) resolvePhotosForMemory(ctx context.Context, userID uuid.UUID, req CreateMemoryRequest) ([]*domain.Photo, string, string, error) {
	if len(req.PhotoIDs) > 0 {
		out := make([]*domain.Photo, 0, len(req.PhotoIDs))
		for _, pid := range req.PhotoIDs {
			ph, err := s.repo.GetPhotoByID(ctx, pid)
			if err == nil && ph.UserID == userID && ph.DeletedAt == nil {
				out = append(out, ph)
			}
		}
		return out, "Custom Memory", fmt.Sprintf("%d selected moments", len(out)), nil
	}

	switch strings.ToLower(strings.TrimSpace(req.SourceType)) {
	case "album":
		albID, err := uuid.Parse(req.SourceID)
		if err != nil {
			return nil, "", "", errors.New("valid album source_id required")
		}
		alb, err := s.repo.GetAlbumByID(ctx, albID)
		if err != nil || alb.UserID != userID {
			return nil, "", "", errors.New("album not found")
		}
		photos, err := s.repo.GetPhotosByAlbumID(ctx, albID)
		return photos, alb.Title, alb.Description, err
	case "person":
		pid, err := uuid.Parse(req.SourceID)
		if err != nil {
			return nil, "", "", errors.New("valid person source_id required")
		}
		person, err := s.repo.GetPerson(ctx, pid, userID)
		if err != nil {
			return nil, "", "", errors.New("person not found")
		}
		photos, err := s.repo.ListPhotosByPerson(ctx, pid, userID)
		return photos, "Moments with " + person.Name, fmt.Sprintf("Featuring %s", person.Name), err
	case "favorites":
		all, err := s.repo.ListPhotosByUser(ctx, userID)
		if err != nil {
			return nil, "", "", err
		}
		var favs []*domain.Photo
		for _, p := range all {
			if p.IsFavorite {
				favs = append(favs, p)
			}
		}
		return favs, "Best of Favorites", fmt.Sprintf("%d favorite moments", len(favs)), nil
	case "place":
		all, err := s.repo.ListPhotosByUser(ctx, userID)
		if err != nil {
			return nil, "", "", err
		}
		var matched []*domain.Photo
		for _, p := range all {
			if strings.EqualFold(photoPlaceLabel(p), req.SourceID) {
				matched = append(matched, p)
			}
		}
		return matched, req.SourceID, fmt.Sprintf("Memories from %s", req.SourceID), nil
	case "tag":
		target := strings.TrimSpace(req.SourceID)
		if target == "" {
			return nil, "", "", errors.New("tag name is required")
		}
		all, err := s.repo.ListPhotosByUser(ctx, userID)
		if err != nil {
			return nil, "", "", err
		}
		var matched []*domain.Photo
		for _, p := range all {
			for _, t := range photoTagsList(p) {
				if strings.EqualFold(t, target) {
					matched = append(matched, p)
					break
				}
			}
		}
		return matched, "#" + target, fmt.Sprintf("%d photos tagged #%s", len(matched), target), nil
	case "prompt":
		return s.selectPhotosByPrompt(ctx, userID, req.Prompt)
	default:
		if strings.TrimSpace(req.Prompt) != "" {
			return s.selectPhotosByPrompt(ctx, userID, req.Prompt)
		}
		all, err := s.repo.ListPhotosByUser(ctx, userID)
		if err != nil {
			return nil, "", "", err
		}
		return reverseSlice(all), "Recent Highlights", "Auto-curated from your library", nil
	}
}

var promptStopwords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "of": true,
	"in": true, "on": true, "at": true, "to": true, "for": true, "from": true,
	"with": true, "by": true, "about": true, "featuring": true, "showing": true,
	"make": true, "create": true, "generate": true, "build": true, "render": true,
	"video": true, "reel": true, "movie": true, "clip": true, "slideshow": true,
	"memory": true, "memories": true, "highlight": true, "highlights": true,
	"photo": true, "photos": true, "picture": true, "pictures": true, "moments": true,
	"my": true, "our": true, "me": true, "all": true, "some": true, "nice": true,
	"warm": true, "cinematic": true, "upbeat": true, "cozy": true, "fast": true, "slow": true,
}

func inferThemeFromPrompt(prompt string) string {
	lower := strings.ToLower(prompt)
	switch {
	case strings.Contains(lower, "cinematic") || strings.Contains(lower, "dramatic") || strings.Contains(lower, "moody") || strings.Contains(lower, "slow"):
		return "cinematic"
	case strings.Contains(lower, "upbeat") || strings.Contains(lower, "party") || strings.Contains(lower, "dance") || strings.Contains(lower, "fast") || strings.Contains(lower, "energetic"):
		return "upbeat"
	default:
		return "warm"
	}
}

func tokenizePrompt(prompt string) []string {
	cleaned := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return r
		}
		return ' '
	}, strings.ToLower(prompt))
	parts := strings.Fields(cleaned)
	seen := map[string]bool{}
	tokens := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) < 2 || promptStopwords[p] || seen[p] {
			continue
		}
		seen[p] = true
		tokens = append(tokens, p)
	}
	return tokens
}

func photoTagsList(p *domain.Photo) []string {
	if p == nil || p.Metadata == nil {
		return nil
	}
	raw, ok := p.Metadata["tags"]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return v
	case []interface{}:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}

func (s *MemoryService) selectPhotosByPrompt(ctx context.Context, userID uuid.UUID, prompt string) ([]*domain.Photo, string, string, error) {
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return nil, "", "", errors.New("prompt cannot be empty")
	}
	all, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return nil, "", "", err
	}
	if len(all) == 0 {
		return nil, "", "", errors.New("at least 1 photo is required to generate a memory video")
	}

	tokens := tokenizePrompt(trimmed)
	lowerPrompt := strings.ToLower(trimmed)
	wantFav := strings.Contains(lowerPrompt, "favorite") || strings.Contains(lowerPrompt, "favourite") || strings.Contains(lowerPrompt, "best")

	albumTitles := map[uuid.UUID]string{}
	if albums, err := s.repo.GetAlbumsByUserID(ctx, userID); err == nil {
		for _, alb := range albums {
			albumTitles[alb.ID] = strings.ToLower(alb.Title + " " + alb.Description)
		}
	}

	personBoost := map[uuid.UUID]int{}
	if people, err := s.repo.ListPeople(ctx, userID); err == nil {
		for _, person := range people {
			pname := strings.ToLower(strings.TrimSpace(person.Name))
			if pname == "" {
				continue
			}
			matchedPerson := strings.Contains(lowerPrompt, pname)
			if !matchedPerson {
				for _, tok := range tokens {
					if strings.Contains(pname, tok) || strings.Contains(tok, pname) {
						matchedPerson = true
						break
					}
				}
			}
			if matchedPerson {
				if pPhotos, perr := s.repo.ListPhotosByPerson(ctx, person.ID, userID); perr == nil {
					for _, ph := range pPhotos {
						personBoost[ph.ID] += 6
					}
				}
			}
		}
	}

	type scoredPhoto struct {
		photo *domain.Photo
		score int
	}
	scored := make([]scoredPhoto, 0, len(all))
	for _, ph := range all {
		sc := personBoost[ph.ID]
		if wantFav && ph.IsFavorite {
			sc += 3
		}
		tags := photoTagsList(ph)
		tagsText := strings.ToLower(strings.Join(tags, " "))
		desc, _ := ph.Metadata["description"].(string)
		titleMeta, _ := ph.Metadata["title"].(string)
		placeText := strings.ToLower(photoPlaceLabel(ph))
		camera, _ := ph.Metadata["camera"].(string)
		albumText := ""
		if ph.AlbumID != nil {
			albumText = albumTitles[*ph.AlbumID]
		}
		dateText := strings.ToLower(ph.CreatedAt.Format("2006 January Jan"))
		if taken, ok := ph.Metadata["taken_at"].(string); ok && taken != "" {
			dateText += " " + strings.ToLower(taken)
		}
		combinedText := strings.ToLower(desc + " " + titleMeta + " " + camera + " " + ph.FilePath + " " + dateText)

		for _, tok := range tokens {
			matched := false
			for _, t := range tags {
				lt := strings.ToLower(t)
				if lt == tok || strings.Contains(lt, tok) {
					sc += 4
					matched = true
					break
				}
			}
			if !matched && strings.Contains(tagsText, tok) {
				sc += 4
			}
			if placeText != "" && strings.Contains(placeText, tok) {
				sc += 3
			}
			if albumText != "" && strings.Contains(albumText, tok) {
				sc += 3
			}
			if strings.Contains(combinedText, tok) {
				sc += 2
			}
		}
		if sc > 0 {
			scored = append(scored, scoredPhoto{photo: ph, score: sc})
		}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].photo.CreatedAt.After(scored[j].photo.CreatedAt)
	})

	title := trimmed
	if len(title) > 52 {
		title = strings.TrimSpace(title[:52]) + "…"
	}
	if len(scored) > 0 {
		out := make([]*domain.Photo, 0, len(scored))
		for _, item := range scored {
			out = append(out, item.photo)
		}
		sub := fmt.Sprintf("Matched %d %s for your prompt", len(out), map[bool]string{true: "photo", false: "photos"}[len(out) == 1])
		return out, title, sub, nil
	}

	// If prompt gave specific keywords that didn't match anything, still fail clearly
	// when content tokens existed; if purely stylistic/mood prompt, curate recent/favorites.
	if len(tokens) > 0 {
		return nil, "", "", fmt.Errorf("no photos matched prompt %q — try another keyword, person, or tag", trimmed)
	}
	return reverseSlice(all), title, "Curated from your library", nil
}

func (s *MemoryService) renderAsync(mv *domain.MemoryVideo, photos []*domain.Photo, secondsPerPhoto float64) {
	ctx, cancel := context.WithTimeout(context.Background(), videoRenderLimit)
	defer cancel()

	fail := func(msg string) {
		mv.Status = "failed"
		mv.ErrorMessage = msg
		mv.UpdatedAt = time.Now()
		_ = s.repo.UpdateMemoryVideo(context.Background(), mv)
	}

	if s.ai == nil || s.fs == nil {
		fail("video rendering service not configured")
		return
	}

	imagesB64 := make([]string, 0, len(photos))
	for _, p := range photos {
		resolved, err := s.fs.Resolve(p.FilePath)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(resolved)
		if err != nil {
			continue
		}
		imagesB64 = append(imagesB64, base64.StdEncoding.EncodeToString(raw))
	}
	if len(imagesB64) == 0 {
		fail("no readable images found for memory video")
		return
	}

	res, err := s.ai.RunVideo(ctx, imagesB64, ai.VideoOptions{
		Title:           mv.Title,
		Subtitle:        mv.Subtitle,
		Theme:           mv.Theme,
		SecondsPerPhoto: secondsPerPhoto,
	}, videoRenderLimit)
	if err != nil {
		log.Printf("[memory-video] render failed for %s: %v", mv.ID, err)
		fail(err.Error())
		return
	}

	mp4Bytes, err := base64.StdEncoding.DecodeString(res.VideoB64)
	if err != nil || len(mp4Bytes) == 0 {
		fail("invalid video payload returned by worker")
		return
	}

	videoPath, err := s.fs.SaveVideo(mv.UserID, mv.ID, mp4Bytes)
	if err != nil {
		fail(err.Error())
		return
	}

	mv.VideoPath = videoPath
	mv.DurationSeconds = res.DurationSeconds
	mv.Status = "completed"
	mv.ErrorMessage = ""
	mv.UpdatedAt = time.Now()
	if err := s.repo.UpdateMemoryVideo(context.Background(), mv); err != nil {
		log.Printf("[memory-video] failed updating DB for %s: %v", mv.ID, err)
	}
}

// AutoGenerateMemories creates up to 3 top curated memory videos that do not already exist.
func (s *MemoryService) AutoGenerateMemories(ctx context.Context, userID uuid.UUID) ([]*domain.MemoryVideo, error) {
	suggestions, err := s.SuggestMemories(ctx, userID)
	if err != nil {
		return nil, err
	}
	existing, _ := s.repo.ListMemoryVideosByUser(ctx, userID)
	seenKeys := make(map[string]bool)
	for _, mv := range existing {
		seenKeys[mv.SourceType+":"+mv.SourceID] = true
	}

	created := make([]*domain.MemoryVideo, 0, 3)
	for _, sug := range suggestions {
		if len(created) >= 3 {
			break
		}
		if seenKeys[sug.SourceType+":"+sug.SourceID] {
			continue
		}
		mv, err := s.GenerateMemoryVideo(ctx, userID, CreateMemoryRequest{
			Title:      sug.Title,
			Subtitle:   sug.Subtitle,
			Theme:      sug.DefaultTheme,
			SourceType: sug.SourceType,
			SourceID:   sug.SourceID,
			PhotoIDs:   sug.PhotoIDs,
		})
		if err == nil {
			created = append(created, mv)
			seenKeys[sug.SourceType+":"+sug.SourceID] = true
		}
	}
	return created, nil
}

// DeleteMemory removes a memory video record and its rendered MP4 file.
func (s *MemoryService) DeleteMemory(ctx context.Context, id, userID uuid.UUID) error {
	mv, err := s.repo.GetMemoryVideoByID(ctx, id, userID)
	if err != nil {
		return err
	}
	if err := s.repo.DeleteMemoryVideo(ctx, id, userID); err != nil {
		return err
	}
	if s.fs != nil {
		_ = s.fs.DeleteVideo(mv.VideoPath)
	}
	return nil
}
