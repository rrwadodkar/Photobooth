package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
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

// FaceService performs automatic face detection + identity matching. It runs
// the worker's detect_faces task, compares each detected face's embedding
// against the user's enrolled reference faces (person_faces), and creates tags
// for confident matches. Uncertain faces are stored in detected_faces as
// "unidentified" so the UI can offer one-click assign (no box drawing).
type FaceService struct {
	repo   repository.Repository
	ai     *ai.Client
	fileStore *storage.FileSystemManager
	tagSvc *PhotoTagService
}

const (
	// maxDistance: embeddings are L2-normalized, so L2 distance is in [0,2].
	// Calibrated on OpenCV FaceRecognizerSF (sf.alignCrop + sf.feature):
	// same-person ~0.0..0.79, different-person (including family) >= 1.02.
	// 0.85 separates them with zero false matches on unrelated guests.
	maxDistance = 0.85
	// clusterDistance: tighter threshold for unsupervised clustering so
	// unrelated faces do not chain into the same cluster.
	clusterDistance = 0.78
	// minMargin: a confident match must also beat the next-best *different*
	// person by this much, to avoid ambiguous two-person frames.
	minMargin = 0.14
	// maxEnrollPerPerson: cap references per person so a person can't bloat
	// the library with near-duplicates.
	maxEnrollPerPerson = 50
	// enrollDedupe: skip enrolling if this face is closer to an existing
	// reference than this (avoids storing the same face repeatedly).
	enrollDedupe = 0.18

	autotagTimeout = 90 * time.Second
)

type detection struct {
	Box [4]float64 `json:"box"` // x, y, w, h normalized 0..1
	Emb []float64  `json:"emb"`
}

// AutotagResult summarises one autotag pass.
type AutotagResult struct {
	PhotoID       uuid.UUID `json:"photo_id"`
	Detections    int       `json:"detections"`
	AutoTagged    int       `json:"autotagged"`
	Unidentified  int       `json:"unidentified"`
}

// NewFaceService wires the face service.
func NewFaceService(repo repository.Repository, aiClient *ai.Client, fileStore *storage.FileSystemManager, tagSvc *PhotoTagService) *FaceService {
	return &FaceService{repo: repo, ai: aiClient, fileStore: fileStore, tagSvc: tagSvc}
}

// AutotagPhoto detects faces in a photo and auto-tags confident matches against
// the user's enrolled references. It is idempotent: re-running replaces the
// photo's detected_faces and only creates tags not already present.
func (s *FaceService) AutotagPhoto(ctx context.Context, userID, photoID uuid.UUID) (*AutotagResult, error) {
	photo, err := s.repo.GetPhotoByID(ctx, photoID)
	if err != nil {
		return nil, fmt.Errorf("get photo: %w", err)
	}
	if photo.UserID != userID {
		return nil, fmt.Errorf("photo not found")
	}

	// Read the image bytes (or video thumbnail) from storage and base64 for the worker.
	absPath, err := s.fileStore.Resolve(photo.FilePath)
	if err != nil {
		return nil, fmt.Errorf("resolve photo path: %w", err)
	}
	readPath := absPath
	if storage.IsVideoExt(absPath) || isVideoPhoto(photo) {
		thumbPath, terr := s.fileStore.EnsureThumbnail(photoID, absPath)
		if terr != nil {
			// Videos without an extracted frame cannot run OpenCV face detection,
			// so mark scanned with 0 detections cleanly instead of reading GBs into RAM.
			_ = s.repo.ReplaceDetectedFaces(ctx, photoID, nil)
			_ = s.repo.MarkPhotoFaceScanned(ctx, photoID)
			return &AutotagResult{PhotoID: photoID}, nil
		}
		readPath = thumbPath
	}
	raw, err := os.ReadFile(readPath)
	if err != nil {
		return nil, fmt.Errorf("read photo: %w", err)
	}
	b64 := base64.StdEncoding.EncodeToString(raw)

	res, err := s.ai.Run(ctx, "detect_faces", b64, autotagTimeout)
	if err != nil {
		return nil, fmt.Errorf("detect_faces: %w", err)
	}
	if res.Status != "completed" {
		return nil, fmt.Errorf("detect_faces failed: %s", res.Message)
	}

	var dets []detection
	if len(res.Faces) > 0 {
		if err := json.Unmarshal(res.Faces, &dets); err != nil {
			return nil, fmt.Errorf("unmarshal detections: %w", err)
		}
	}
	if dets == nil {
		dets = []detection{}
	}

	// Load enrolled reference faces (only this user's).
	refs, err := s.repo.ListPersonFaces(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list person faces: %w", err)
	}
	// Group references by person so we take the best per person.
	type personRef struct {
		personID uuid.UUID
		emb      []float64
	}
	byPerson := make(map[uuid.UUID][][]float64)
	for _, r := range refs {
		byPerson[r.PersonID] = append(byPerson[r.PersonID], r.Embedding)
	}

	result := &AutotagResult{PhotoID: photoID, Detections: len(dets)}
	facesOut := make([]domain.DetectedFace, 0, len(dets))

	// Existing tags on this photo (to avoid duplicate auto-tags).
	existing, _ := s.repo.ListTagsByPhoto(ctx, photoID)
	taggedPersons := make(map[uuid.UUID]bool)
	for _, t := range existing {
		taggedPersons[t.PersonID] = true
	}

	for _, d := range dets {
		bestPerson, bestDist, secondPerson, secondDist := bestMatch(d.Emb, byPerson)
		df := domain.DetectedFace{
			ID:        uuid.New(),
			PhotoID:   photoID,
			UserID:    userID,
			X:         d.Box[0],
			Y:         d.Box[1],
			W:         d.Box[2],
			H:         d.Box[3],
			Embedding: d.Emb,
			CreatedAt: time.Now(),
		}
		if bestDist <= maxDistance && (secondPerson == bestPerson || secondDist-bestDist >= minMargin) && !taggedPersons[bestPerson] {
			// Confident auto-match: create the tag and record the match.
			if _, err := s.tagSvc.TagPhoto(ctx, userID, photoID, bestPerson, &d.Box); err != nil {
				return nil, fmt.Errorf("autotag create tag: %w", err)
			}
			pid := bestPerson
			df.PersonID = &pid
			df.Score = &bestDist
			taggedPersons[bestPerson] = true
			result.AutoTagged++
		} else {
			// Unidentified (or ambiguous) -> one-click assign later.
			score := bestDist
			df.Score = &score
			result.Unidentified++
		}
		facesOut = append(facesOut, df)
	}

	if err := s.repo.ReplaceDetectedFaces(ctx, photoID, facesOut); err != nil {
		return nil, fmt.Errorf("replace detected faces: %w", err)
	}
	_ = s.repo.MarkPhotoFaceScanned(ctx, photoID)
	return result, nil
}

// ListDetectedFacesForPhoto returns all detections for a photo (for the UI to
// render auto-faces and offer one-click assign for unidentified ones).
func (s *FaceService) ListDetectedFacesForPhoto(ctx context.Context, userID, photoID uuid.UUID) ([]*domain.DetectedFace, error) {
	faces, err := s.repo.ListDetectedFaces(ctx, photoID)
	if err != nil {
		return nil, err
	}
	// Enforce ownership: only return faces whose photo belongs to the user.
	photo, err := s.repo.GetPhotoByID(ctx, photoID)
	if err != nil {
		return nil, fmt.Errorf("get photo: %w", err)
	}
	if photo.UserID != userID {
		return nil, fmt.Errorf("photo not found")
	}
	return faces, nil
}

func isVideoPhoto(p *domain.Photo) bool {
	if p == nil || p.Metadata == nil {
		return false
	}
	if mt, _ := p.Metadata["media_type"].(string); strings.EqualFold(mt, "video") {
		return true
	}
	if ct, _ := p.Metadata["content_type"].(string); strings.HasPrefix(strings.ToLower(ct), "video/") {
		return true
	}
	return false
}

// bestMatch finds the nearest enrolled person and the nearest *different*
// person to a detection embedding. Returns (bestPerson, bestDist, secondPerson, secondDist).
func bestMatch(emb []float64, byPerson map[uuid.UUID][][]float64) (uuid.UUID, float64, uuid.UUID, float64) {
	type scored struct {
		person uuid.UUID
		dist   float64
	}
	var all []scored
	for personID, embs := range byPerson {
		bestForPerson := float64(1 << 62)
		for _, e := range embs {
			if d := l2(emb, e); d < bestForPerson {
				bestForPerson = d
			}
		}
		all = append(all, scored{personID, bestForPerson})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].dist < all[j].dist })
	if len(all) == 0 {
		return uuid.Nil, 1, uuid.Nil, 1
	}
	best := all[0]
	if len(all) > 1 {
		return best.person, best.dist, all[1].person, all[1].dist
	}
	return best.person, best.dist, uuid.Nil, 1
}

// l2 is Euclidean distance between two equal-length vectors.
func l2(a, b []float64) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	var sum float64
	for i := 0; i < n; i++ {
		d := a[i] - b[i]
		sum += d * d
	}
	// Pad shorter vector (shouldn't happen with consistent 128-d embeddings).
	for i := n; i < len(b); i++ {
		sum += b[i] * b[i]
	}
	for i := n; i < len(a); i++ {
		sum += a[i] * a[i]
	}
	return math.Sqrt(sum)
}

// AssignDetectedFace performs a one-click assign: tags the detected face box to
// the given person AND enrolls that face as a new reference so future and
// existing matching faces auto-identify this person.
func (s *FaceService) AssignDetectedFace(ctx context.Context, userID, photoID, detectedFaceID, personID uuid.UUID) (*domain.PhotoTag, error) {
	df, err := s.repo.GetDetectedFace(ctx, detectedFaceID, userID)
	if err != nil {
		return nil, fmt.Errorf("get detected face: %w", err)
	}
	if df.PhotoID != photoID {
		return nil, fmt.Errorf("detected face does not belong to photo")
	}
	// Verify the person belongs to the user.
	if _, err := s.repo.GetPerson(ctx, personID, userID); err != nil {
		return nil, fmt.Errorf("person not found")
	}
	tag, err := s.assignSingleFace(ctx, userID, df, personID)
	if err != nil {
		return nil, err
	}
	_, _ = s.MatchUnidentifiedFaces(ctx, userID)
	return tag, nil
}

func (s *FaceService) assignSingleFace(ctx context.Context, userID uuid.UUID, df *domain.DetectedFace, personID uuid.UUID) (*domain.PhotoTag, error) {
	var tag *domain.PhotoTag
	if existingTags, err := s.repo.ListTagsByPhoto(ctx, df.PhotoID); err == nil {
		for _, t := range existingTags {
			if t.PersonID == personID {
				tag = t
				break
			}
		}
	}
	if tag == nil {
		box := [4]float64{df.X, df.Y, df.W, df.H}
		created, err := s.tagSvc.TagPhoto(ctx, userID, df.PhotoID, personID, &box)
		if err != nil {
			return nil, fmt.Errorf("assign create tag: %w", err)
		}
		tag = created
	}
	if len(df.Embedding) > 0 {
		_ = s.enrollFace(ctx, userID, personID, df.Embedding)
	}
	if err := s.repo.SetDetectedFaceMatch(ctx, df.ID, personID); err != nil {
		return nil, fmt.Errorf("mark detected face: %w", err)
	}
	if s.fileStore != nil {
		s.fileStore.DeleteFaceAvatar(personID)
	}
	return tag, nil
}

// GetPersonAvatar returns a cached cropped JPEG avatar path for a person if a boxed face exists.
func (s *FaceService) GetPersonAvatar(ctx context.Context, personID, userID uuid.UUID) (string, error) {
	if s.fileStore == nil {
		return "", fmt.Errorf("storage not configured")
	}
	filePath, box, err := s.repo.GetPersonAvatarSource(ctx, personID, userID)
	if err != nil {
		return "", err
	}
	resolved, err := s.fileStore.Resolve(filePath)
	if err != nil {
		return "", err
	}
	return s.fileStore.EnsureFaceAvatar(personID, resolved, box)
}

// GetDetectedFaceCrop returns a cached cropped JPEG thumbnail for any detected face owned by userID.
func (s *FaceService) GetDetectedFaceCrop(ctx context.Context, faceID, userID uuid.UUID) (string, error) {
	if s.fileStore == nil {
		return "", fmt.Errorf("storage not configured")
	}
	df, err := s.repo.GetDetectedFace(ctx, faceID, userID)
	if err != nil {
		return "", err
	}
	photo, err := s.repo.GetPhotoByID(ctx, df.PhotoID)
	if err != nil {
		return "", err
	}
	if photo.UserID != userID || photo.DeletedAt != nil {
		return "", fmt.Errorf("photo not found")
	}
	resolved, err := s.fileStore.Resolve(photo.FilePath)
	if err != nil {
		return "", err
	}
	return s.fileStore.EnsureDetectedFaceCrop(faceID, resolved, [4]float64{df.X, df.Y, df.W, df.H})
}

// enrollFace adds an embedding as a reference for a person, de-duplicating
// against existing references and capping the library per person.
func (s *FaceService) enrollFace(ctx context.Context, userID, personID uuid.UUID, emb []float64) error {
	existing, err := s.repo.ListPersonFaces(ctx, userID)
	if err != nil {
		return err
	}
	perPerson := 0
	for _, r := range existing {
		if r.PersonID == personID {
			perPerson++
			if l2(emb, r.Embedding) < enrollDedupe {
				return nil // already enrolled
			}
		}
	}
	if perPerson >= maxEnrollPerPerson {
		return nil // at cap
	}
	pf := &domain.PersonFace{
		ID:        uuid.New(),
		UserID:    userID,
		PersonID:  personID,
		Embedding: emb,
		CreatedAt: time.Now(),
	}
	return s.repo.AddPersonFace(ctx, pf)
}

// detectPhoto runs detect_faces on a stored photo and returns the raw
// detections (normalized boxes + embeddings). Shared by autotag and harvest.
func (s *FaceService) detectPhoto(ctx context.Context, photo *domain.Photo) ([]detection, error) {
	absPath, err := s.fileStore.Resolve(photo.FilePath)
	if err != nil {
		return nil, fmt.Errorf("resolve photo path: %w", err)
	}
	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("read photo: %w", err)
	}
	return s.detectBytes(ctx, raw)
}

// detectBytes runs detect_faces on raw image bytes and returns the detections.
func (s *FaceService) detectBytes(ctx context.Context, raw []byte) ([]detection, error) {
	b64 := base64.StdEncoding.EncodeToString(raw)
	res, err := s.ai.Run(ctx, "detect_faces", b64, autotagTimeout)
	if err != nil {
		return nil, fmt.Errorf("detect_faces: %w", err)
	}
	if res.Status != "completed" {
		return nil, fmt.Errorf("detect_faces failed: %s", res.Message)
	}
	var dets []detection
	if len(res.Faces) > 0 {
		if err := json.Unmarshal(res.Faces, &dets); err != nil {
			return nil, fmt.Errorf("unmarshal detections: %w", err)
		}
	}
	if dets == nil {
		dets = []detection{}
	}
	return dets, nil
}

// HarvestReference bootstraps a person's reference library from a manual tag
// that already has a bounding box: it re-runs detection on the photo, finds the
// detection whose box best overlaps the tagged box, and enrolls that face. This
// lets a user tag someone once by hand and have all future photos auto-identify
// them. It is best-effort and idempotent (dedupe inside enrollFace).
func (s *FaceService) HarvestReference(ctx context.Context, userID, photoID, personID uuid.UUID, box *[4]float64) error {
	if box == nil {
		return nil // no box -> can't localize the face to harvest
	}
	photo, err := s.repo.GetPhotoByID(ctx, photoID)
	if err != nil {
		return fmt.Errorf("get photo: %w", err)
	}
	if photo.UserID != userID {
		return fmt.Errorf("photo not found")
	}
	dets, err := s.detectPhoto(ctx, photo)
	if err != nil {
		return err
	}
	// Pick the detection with the highest box overlap with the tagged box.
	bestIdx := -1
	bestIOU := 0.0
	for i, d := range dets {
		if iou(*box, d.Box) > bestIOU {
			bestIOU = iou(*box, d.Box)
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil
	}
	if err := s.enrollFace(ctx, userID, personID, dets[bestIdx].Emb); err != nil {
		return err
	}
	_, _ = s.MatchUnidentifiedFaces(ctx, userID)
	return nil
}

// iou computes intersection-over-union of two normalized [x,y,w,h] boxes.
func iou(a, b [4]float64) float64 {
	ax1, ay1 := a[0], a[1]
	ax2, ay2 := a[0]+a[2], a[1]+a[3]
	bx1, by1 := b[0], b[1]
	bx2, by2 := b[0]+b[2], b[1]+b[3]

	ix1, iy1 := max(ax1, bx1), max(ay1, by1)
	ix2, iy2 := min(ax2, bx2), min(ay2, by2)
	iw, ih := ix2-ix1, iy2-iy1
	if iw <= 0 || ih <= 0 {
		return 0
	}
	inter := iw * ih
	areaA := (ax2 - ax1) * (ay2 - ay1)
	areaB := (bx2 - bx1) * (by2 - by1)
	union := areaA + areaB - inter
	if union <= 0 {
		return 0
	}
	return inter / union
}

// EnrollFacesFromImages detects faces in each supplied image and enrolls every
// face as a reference for the given person (dedup'd + capped by enrollFace).
// Used by the "known faces" import so a person's reference library can be
// bootstrapped from a handful of photos.
func (s *FaceService) EnrollFacesFromImages(ctx context.Context, userID, personID uuid.UUID, images [][]byte) (int, error) {
	if _, err := s.repo.GetPerson(ctx, personID, userID); err != nil {
		return 0, fmt.Errorf("person not found")
	}
	enrolled := 0
	for _, img := range images {
		dets, err := s.detectBytes(ctx, img)
		if err != nil {
			continue // skip unreadable image, keep going
		}
		for _, d := range dets {
			if err := s.enrollFace(ctx, userID, personID, d.Emb); err != nil {
				continue
			}
			enrolled++
		}
	}
	return enrolled, nil
}

// BackfillUserPhotos re-runs automatic detection+matching on every photo the
// user has that is not yet fully tagged, so newly-enrolled references retro-
// activelectively tag existing photos. It is idempotent (ReplaceDetectedFaces +
// skip-if-already-tagged). Returns the number of photos re-scanned.
func (s *FaceService) BackfillUserPhotos(ctx context.Context, userID uuid.UUID) (int, error) {
	photos, err := s.repo.ListPhotosByUser(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("list user photos: %w", err)
	}
	scanned := 0
	for _, ph := range photos {
		// Skip photos that already have at least one tag AND are fully
		// identified (no unidentified faces) — nothing new to match.
		faces, err := s.repo.ListDetectedFaces(ctx, ph.ID)
		if err != nil {
			continue
		}
		needs := len(faces) == 0
		if !needs {
			for _, f := range faces {
				if f.PersonID == nil {
					needs = true
					break
				}
			}
		}
		if !needs {
			continue
		}
		if _, err := s.AutotagPhoto(ctx, userID, ph.ID); err != nil {
			continue
		}
		scanned++
	}
	return scanned, nil
}

// ClusterUnidentifiedFaces groups unidentified detected faces across the user's
// library by embedding proximity (L2 <= maxDistance), returning clusters sorted
// largest-first so users can name a whole cluster at once.
func (s *FaceService) ClusterUnidentifiedFaces(ctx context.Context, userID uuid.UUID) ([]domain.FaceCluster, error) {
	faces, err := s.repo.ListUnidentifiedDetectedFaces(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list unidentified faces: %w", err)
	}
	return clusterFacesByEmbedding(faces, clusterDistance), nil
}

func clusterFacesByEmbedding(faces []*domain.DetectedFace, threshold float64) []domain.FaceCluster {
	clusters := make([]domain.FaceCluster, 0)
	centroids := make([][]float64, 0)
	sums := make([][]float64, 0)
	for _, f := range faces {
		if f == nil || len(f.Embedding) == 0 {
			continue
		}
		bestIdx := -1
		bestDist := threshold + 1
		for idx := range clusters {
			if clusters[idx].SampleFace != nil && l2(f.Embedding, clusters[idx].SampleFace.Embedding) > clusterDistance*1.12 {
				continue
			}
			if d := l2(f.Embedding, centroids[idx]); d <= threshold && d < bestDist {
				bestDist = d
				bestIdx = idx
			}
		}
		if bestIdx >= 0 {
			clusters[bestIdx].Faces = append(clusters[bestIdx].Faces, f)
			clusters[bestIdx].Count = len(clusters[bestIdx].Faces)
			sum := sums[bestIdx]
			if len(sum) == len(f.Embedding) {
				var normSq float64
				for i, v := range f.Embedding {
					sum[i] += v
					normSq += sum[i] * sum[i]
				}
				if norm := math.Sqrt(normSq); norm > 0 {
					for i, v := range sum {
						centroids[bestIdx][i] = v / norm
					}
				}
			}
		} else {
			sum := append([]float64(nil), f.Embedding...)
			centroid := normalizeVec(f.Embedding)
			clusters = append(clusters, domain.FaceCluster{
				ID:         f.ID.String(),
				Count:      1,
				SampleFace: f,
				Faces:      []*domain.DetectedFace{f},
			})
			sums = append(sums, sum)
			centroids = append(centroids, centroid)
		}
	}
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].Count > clusters[j].Count
	})
	return clusters
}

func normalizeVec(v []float64) []float64 {
	out := make([]float64, len(v))
	var normSq float64
	for _, x := range v {
		normSq += x * x
	}
	norm := math.Sqrt(normSq)
	if norm == 0 {
		copy(out, v)
		return out
	}
	for i, x := range v {
		out[i] = x / norm
	}
	return out
}

// MatchUnidentifiedFaces compares every unidentified detected face's stored
// embedding against the user's enrolled references and auto-tags confident
// matches without re-running face detection on images.
func (s *FaceService) MatchUnidentifiedFaces(ctx context.Context, userID uuid.UUID) (int, error) {
	refs, err := s.repo.ListPersonFaces(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("list person faces: %w", err)
	}
	if len(refs) == 0 {
		return 0, nil
	}
	byPerson := make(map[uuid.UUID][][]float64)
	for _, r := range refs {
		if len(r.Embedding) > 0 {
			byPerson[r.PersonID] = append(byPerson[r.PersonID], r.Embedding)
		}
	}
	if len(byPerson) == 0 {
		return 0, nil
	}

	unidentified, err := s.repo.ListUnidentifiedDetectedFaces(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("list unidentified faces: %w", err)
	}
	if len(unidentified) == 0 {
		return 0, nil
	}

	photoTagged := make(map[uuid.UUID]map[uuid.UUID]bool)
	updatedPeople := make(map[uuid.UUID]bool)
	matched := 0

	for _, df := range unidentified {
		if df == nil || len(df.Embedding) == 0 {
			continue
		}
		bestPerson, bestDist, secondPerson, secondDist := bestMatch(df.Embedding, byPerson)
		if bestPerson == uuid.Nil || bestDist > maxDistance {
			continue
		}
		if secondPerson != uuid.Nil && secondPerson != bestPerson && secondDist-bestDist < minMargin {
			continue
		}

		if err := s.repo.SetDetectedFaceMatch(ctx, df.ID, bestPerson); err != nil {
			continue
		}
		taggedMap, loaded := photoTagged[df.PhotoID]
		if !loaded {
			taggedMap = make(map[uuid.UUID]bool)
			if tags, err := s.repo.ListTagsByPhoto(ctx, df.PhotoID); err == nil {
				for _, t := range tags {
					taggedMap[t.PersonID] = true
				}
			}
			photoTagged[df.PhotoID] = taggedMap
		}
		if !taggedMap[bestPerson] {
			box := [4]float64{df.X, df.Y, df.W, df.H}
			if _, err := s.tagSvc.TagPhoto(ctx, userID, df.PhotoID, bestPerson, &box); err == nil {
				taggedMap[bestPerson] = true
			}
		}
		updatedPeople[bestPerson] = true
		matched++
	}
	if s.fileStore != nil {
		for pid := range updatedPeople {
			s.fileStore.DeleteFaceAvatar(pid)
		}
	}
	return matched, nil
}

// AssignCluster assigns multiple unidentified detected face IDs to a person in
// one pass and then auto-tags any remaining matching unidentified faces.
func (s *FaceService) AssignCluster(ctx context.Context, userID uuid.UUID, faceIDs []uuid.UUID, personID uuid.UUID) (int, int, error) {
	if _, err := s.repo.GetPerson(ctx, personID, userID); err != nil {
		return 0, 0, fmt.Errorf("person not found")
	}
	assigned := 0
	for _, fid := range faceIDs {
		df, err := s.repo.GetDetectedFace(ctx, fid, userID)
		if err != nil {
			continue
		}
		if _, err := s.assignSingleFace(ctx, userID, df, personID); err == nil {
			assigned++
		}
	}
	autoMatched, _ := s.MatchUnidentifiedFaces(ctx, userID)
	return assigned, autoMatched, nil
}
