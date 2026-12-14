package service

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/pkg/storage"
)

// SpamScanSummary reports the outcome of a spam scan pass.
type SpamScanSummary struct {
	Scanned        int `json:"scanned"`
	SpamCount      int `json:"spam_count"`
	NewlyFlagged   int `json:"newly_flagged"`
	Cleared        int `json:"cleared"`
	UnscannedFaces int `json:"unscanned_faces"`
}

// SpamService classifies cluttered images (memes, screenshots, documents/receipts,
// and images with zero detected faces) into the smart Spam view without altering
// the user's underlying albums or folders.
type SpamService struct {
	repo repository.Repository
}

func NewSpamService(repo repository.Repository) *SpamService {
	return &SpamService{repo: repo}
}

var exactClutterTags = map[string]string{
	"meme":           "meme",
	"memes":          "meme",
	"reaction meme":  "meme",
	"comic":          "meme",
	"cartoon":        "meme",
	"sticker":        "meme",
	"screenshot":     "screenshot",
	"screen shot":    "screenshot",
	"screen capture": "screenshot",
	"chat":           "screenshot",
	"social media":   "screenshot",
	"receipt":        "receipt",
	"invoice":        "receipt",
	"bill":           "receipt",
	"ticket":         "receipt",
	"document":       "document",
	"flyer":          "document",
	"poster":         "document",
	"brochure":       "document",
	"menu":           "document",
	"qr code":        "document",
	"barcode":        "document",
	"whiteboard":     "document",
	"text graphic":   "document",
	"text":           "document",
}

var clutterDescPatterns = []struct {
	re     *regexp.Regexp
	reason string
}{
	{re: regexp.MustCompile(`(?i)\bmemes?\b`), reason: "meme"},
	{re: regexp.MustCompile(`(?i)\bscreen\s*shots?\b|\bscreen\s+capture\b|\bchat\s+(?:window|screen|screenshot|message)\b`), reason: "screenshot"},
	{re: regexp.MustCompile(`(?i)\breceipts?\b|\binvoices?\b|\bboarding\s+pass\b`), reason: "receipt"},
	{re: regexp.MustCompile(`(?i)\b(?:qr\s*code|barcode|whiteboard|flyer|poster|scanned\s+document|printed\s+page|text\s+graphic)\b`), reason: "document"},
}

// ClassifyCandidate evaluates a photo row and returns (spam_status, spam_reason).
// Empty status ("") clears any stale auto-flag; "not_spam" preserves manual user whitelists.
func ClassifyCandidate(row domain.SpamScanRow) (string, string) {
	ph := row.Photo
	if ph == nil || ph.DeletedAt != nil {
		return "", ""
	}
	if ph.SpamStatus == "not_spam" {
		return "not_spam", ""
	}
	if ph.IsFavorite {
		return "", ""
	}
	if storage.IsVideoExt(ph.FilePath) || isVideoPhoto(ph) {
		return "", ""
	}

	// 1. Check filename hints (e.g., Screenshot_20261214...png).
	baseLower := strings.ToLower(filepath.Base(ph.FilePath))
	if strings.HasPrefix(baseLower, "screenshot") || strings.Contains(baseLower, "screenshot_") {
		return "spam", "screenshot"
	}

	// 2. Check AI tags & scene description for memes, screenshots, receipts, documents.
	if ph.Metadata != nil {
		for _, tag := range photoTagsSlice(ph.Metadata["tags"]) {
			norm := strings.ToLower(strings.TrimSpace(tag))
			if reason, ok := exactClutterTags[norm]; ok {
				return "spam", reason
			}
		}
		if desc, ok := ph.Metadata["description"].(string); ok && strings.TrimSpace(desc) != "" {
			for _, pat := range clutterDescPatterns {
				if pat.re.MatchString(desc) {
					return "spam", pat.reason
				}
			}
		}
	}

	// 3. Zero detected faces after face scan completes (provided no person was manually tagged).
	if row.FaceScanned && row.FaceCount == 0 && row.TagCount == 0 {
		return "spam", "no_faces"
	}

	return "", ""
}

// ScanUser re-evaluates all active user images and updates spam_status/spam_reason in batches.
func (s *SpamService) ScanUser(ctx context.Context, userID uuid.UUID) (*SpamScanSummary, error) {
	rows, err := s.repo.ScanSpamCandidates(ctx, userID)
	if err != nil {
		return nil, err
	}

	type bucketKey struct {
		status string
		reason string
	}
	updates := map[bucketKey][]uuid.UUID{}
	summary := &SpamScanSummary{Scanned: len(rows)}

	for _, row := range rows {
		if row.Photo == nil {
			continue
		}
		if !row.FaceScanned && !storage.IsVideoExt(row.Photo.FilePath) && !isVideoPhoto(row.Photo) {
			summary.UnscannedFaces++
		}
		wantStatus, wantReason := ClassifyCandidate(row)
		if wantStatus == "spam" {
			summary.SpamCount++
		}
		if row.Photo.SpamStatus != wantStatus || row.Photo.SpamReason != wantReason {
			key := bucketKey{status: wantStatus, reason: wantReason}
			updates[key] = append(updates[key], row.Photo.ID)
			if wantStatus == "spam" && row.Photo.SpamStatus != "spam" {
				summary.NewlyFlagged++
			} else if wantStatus == "" && row.Photo.SpamStatus == "spam" {
				summary.Cleared++
			}
		}
	}

	for key, ids := range updates {
		if _, err := s.repo.UpdatePhotoSpamStatus(ctx, userID, ids, key.status, key.reason); err != nil {
			return nil, err
		}
	}
	return summary, nil
}

// ScanAllUsers sweeps every user library in the database.
func (s *SpamService) ScanAllUsers(ctx context.Context) (int, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	users, err := s.repo.ListUsersWithPhotos(ctx)
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, uid := range users {
		if ctx.Err() != nil {
			break
		}
		sum, err := s.ScanUser(ctx, uid)
		if err != nil {
			continue
		}
		changed += sum.NewlyFlagged + sum.Cleared
	}
	return changed, nil
}

// ListSpam returns active photos flagged as spam for userID.
func (s *SpamService) ListSpam(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	photos, err := s.repo.ListSpamPhotos(ctx, userID)
	if err != nil {
		return nil, err
	}
	return normalizePhotos(photos), nil
}

// MarkNotSpam whitelists the given photos so background scans keep them out of Spam.
func (s *SpamService) MarkNotSpam(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID) (int, error) {
	return s.repo.UpdatePhotoSpamStatus(ctx, userID, photoIDs, "not_spam", "")
}

// MoveToTrash soft-deletes either the requested spam photo IDs or all currently
// flagged spam photos for userID.
func (s *SpamService) MoveToTrash(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID) (int, error) {
	if len(photoIDs) == 0 {
		spamPhotos, err := s.repo.ListSpamPhotos(ctx, userID)
		if err != nil {
			return 0, err
		}
		for _, p := range spamPhotos {
			if p != nil {
				photoIDs = append(photoIDs, p.ID)
			}
		}
	}
	trashed := 0
	for _, id := range photoIDs {
		if err := s.repo.SoftDeletePhoto(ctx, id, userID); err == nil {
			trashed++
		}
	}
	return trashed, nil
}
