package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"photobooth-api/internal/ai"
	"photobooth-api/internal/domain"
	"photobooth-api/internal/scanner"
	"photobooth-api/internal/service" // Contains VaultClient
	"photobooth-api/pkg/storage"
)

// userIDContextKey is the context key used to store the authenticated user's ID.
const userIDContextKey = "userID"

// Handler holds dependencies for all API handlers.
type Handler struct {
	AuthService     *service.AuthService
	AlbumService    *service.AlbumService
	VaultClient     *service.VaultClient       // Dependency for secret retrieval
	AI              *ai.Client                 // AI job producer (Redis-backed)
	PhotoService    *service.PhotoService      // Photo upload/retrieval (filesystem + DB)
	Storage         *storage.FileSystemManager // Serves stored photo bytes
	PersonService   *service.PersonService     // People directory
	PhotoTagService *service.PhotoTagService   // Person tags on photos
	FaceService     *service.FaceService       // Automatic face detection + matching
	TagService      *service.TagService        // AI keyword tags and EXIF location
	Scanner         *scanner.Scanner            // Library folder scanner (manual trigger)
	MemoryService   *service.MemoryService      // Auto-curated memory highlight videos
	FamilyService   *service.FamilyService      // User-defined families grouping people
	SpamService     *service.SpamService        // Automated spam/clutter album classifier
	OrganizeService *service.OrganizeService    // Duplicate scan & auto-organize by Place / Timeline Months
	MaxUploadBytes  int64                       // Configurable single/chunked upload cap (defaults to 4 GiB)
	ReadyCheck      func(context.Context) error // Optional readiness probe (DB/Redis)
}

const defaultMaxUploadBytes int64 = 4 << 30 // 4 GiB

func (h *Handler) maxUploadLimit() int64 {
	if h.MaxUploadBytes > 0 {
		return h.MaxUploadBytes
	}
	return defaultMaxUploadBytes
}

func NewHandler(authSvc *service.AuthService, albumSvc *service.AlbumService, vaultClient *service.VaultClient, aiClient *ai.Client, photoSvc *service.PhotoService, fileStore *storage.FileSystemManager, personSvc *service.PersonService, tagSvc *service.PhotoTagService, faceSvc *service.FaceService, tagSvcTag *service.TagService, scannerSvc *scanner.Scanner) *Handler {
	return &Handler{
		AuthService:     authSvc,
		AlbumService:    albumSvc,
		VaultClient:     vaultClient,
		AI:              aiClient,
		PhotoService:    photoSvc,
		Storage:         fileStore,
		PersonService:   personSvc,
		PhotoTagService: tagSvc,
		FaceService:     faceSvc,
		TagService:      tagSvcTag,
		Scanner:         scannerSvc,
	}
}

// TokenClaims is an alias to domain.TokenClaims for JWT parsing.
type TokenClaims = domain.TokenClaims

// getJWTSecret fetches the signing secret safely even when VaultClient is nil in local dev.
func (h *Handler) getJWTSecret(ctx context.Context) (string, error) {
	return h.VaultClient.GetSecret(ctx, "secret/data/photobooth/jwt_secret", "jwt_secret")
}

// --- JWT Middleware ---\n
// JWTAuthMiddleware validates the Bearer token and sets the user context.\n
func JWTAuthMiddleware(h *Handler) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				respondError(w, http.StatusUnauthorized, map[string]string{"error": "missing or malformed authorization header"})
				return
			}

			tokenString := strings.TrimPrefix(authHeader, "Bearer ")
			claims := &TokenClaims{}

			jwtSecret, err := h.getJWTSecret(r.Context())
			if err != nil {
				respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "cannot authenticate: secret unavailable from Vault"})
				return
			}

			token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, http.ErrHandlerTimeout
				}
				// Use the secret retrieved from Vault
				return []byte(jwtSecret), nil
			})

			if err != nil || !token.Valid || claims.Scope == "media" {
				respondError(w, http.StatusUnauthorized, map[string]string{"error": "invalid or expired token"})
				return
			}
			if h != nil && h.AI != nil && h.AI.IsTokenRevoked(r.Context(), tokenString) {
				respondError(w, http.StatusUnauthorized, map[string]string{"error": "token has been revoked"})
				return
			}

			ctx := context.WithValue(r.Context(), userIDContextKey, claims.UserID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// GetUserIDFromContext extracts the user ID from the request context.
func GetUserIDFromContext(ctx context.Context) uuid.UUID {
	v := ctx.Value(userIDContextKey)
	if uid, ok := v.(uuid.UUID); ok {
		return uid
	}
	return uuid.Nil
}

// --- Auth Handlers ---\n
// RegisterHandler handles user registration (Username, Email, Password).\n
func (h *Handler) RegisterHandler(w http.ResponseWriter, r *http.Request) {
	var req domain.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	// Explicit server-side validation. (Gin's `binding:"required"` tags on the
	// struct are inert unless ShouldBindJSON is used, so we validate here.)
	if strings.EqualFold(os.Getenv("ALLOW_REGISTRATION"), "false") {
		respondError(w, http.StatusForbidden, map[string]string{"error": "registration is disabled by the administrator"})
		return
	}
	if err := validateRegister(req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	user, err := h.AuthService.RegisterUser(r.Context(), req)
	if err != nil {
		respondError(w, http.StatusConflict, map[string]string{"error": "could not create account with these details"})
		return
	}

	respondJSON(w, http.StatusCreated, map[string]string{
		"message": "User registered successfully",
		"user_id": user.ID.String(),
	})
}

// AnalyzeHandler accepts an image (base64) + task_type and enqueues an AI job,
// returning a job_id the client can poll via GetAnalyzeHandler.
func (h *Handler) AnalyzeHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskType    string `json:"task_type"`
		ImageBase64 string `json:"image_base64"`
		Provider    string `json:"provider,omitempty"`
		Model       string `json:"model,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if req.TaskType != "scene" && req.TaskType != "faces" {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "task_type must be 'scene' or 'faces'"})
		return
	}
	if req.ImageBase64 == "" {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "image_base64 is required"})
		return
	}

	var opts []ai.EnqueueOption
	if req.Provider != "" || req.Model != "" {
		opts = append(opts, ai.WithProvider(req.Provider), ai.WithModel(req.Model))
	} else if uid := GetUserIDFromContext(r.Context()); uid != uuid.Nil && h.PersonService != nil {
		if settings, err := h.getUserAISettings(r.Context(), uid); err == nil && settings != nil {
			opts = append(opts, ai.WithConfig(&ai.InferenceConfig{
				Provider:          settings.Provider,
				BaseURL:           settings.BaseURL,
				Model:             settings.Model,
				APIKey:            settings.APIKey,
				FallbackProviders: settings.FallbackProviders,
				TimeoutSeconds:    settings.TimeoutSeconds,
				MaxTokens:         settings.MaxTokens,
			}))
		}
	}

	jobID, err := h.AI.Enqueue(r.Context(), req.TaskType, req.ImageBase64, opts...)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to enqueue job"})
		return
	}
	if uid := GetUserIDFromContext(r.Context()); uid != uuid.Nil {
		h.AI.SetJobOwner(r.Context(), jobID, uid.String())
	}
	respondJSON(w, http.StatusAccepted, map[string]string{
		"job_id":    jobID,
		"status":    "queued",
		"task_type": req.TaskType,
	})
}

// GetAnalyzeHandler retrieves a previously enqueued AI job's result.
func (h *Handler) GetAnalyzeHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	jobID := mux.Vars(r)["id"]
	if jobID == "" {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "job id required"})
		return
	}
	if !h.AI.IsJobOwnedBy(r.Context(), jobID, userID.String()) {
		respondError(w, http.StatusNotFound, map[string]string{"error": "analysis job not found"})
		return
	}
	res, ok, err := h.AI.GetResult(r.Context(), jobID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to fetch result"})
		return
	}
	if !ok {
		respondJSON(w, http.StatusAccepted, map[string]string{"job_id": jobID, "status": "pending"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"job_id": jobID,
		"status": res.Status,
		"result": map[string]interface{}{
			"scene": res.Scene,
			"faces": res.Faces,
		},
	})
}

// UploadPhotoHandler accepts a multipart/form-data upload (field "file") into
// an album and returns the created photo record.
func (h *Handler) UploadPhotoHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	albumID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album id"})
		return
	}

	// Enforce that the album belongs to the user.
	albums, err := h.AlbumService.GetAlbumsByUserID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load albums"})
		return
	}
	owned := false
	for _, a := range albums {
		if a.ID == albumID {
			owned = true
			break
		}
	}
	if !owned {
		respondError(w, http.StatusNotFound, map[string]string{"error": "album not found"})
		return
	}

	// Stream multipart upload directly into storage (supports multi-GB videos up to MaxUploadBytes).
	maxBytes := h.maxUploadLimit()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	mr, err := r.MultipartReader()
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "missing multipart/form-data upload"})
		return
	}
	var (
		filePart        io.ReadCloser
		origFilename    string
		partContentType string
	)
	for {
		part, perr := mr.NextPart()
		if perr == io.EOF {
			break
		}
		if perr != nil {
			var maxErr *http.MaxBytesError
			if errors.As(perr, &maxErr) {
				respondError(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("upload exceeds %d MB limit", maxBytes>>20)})
				return
			}
			respondError(w, http.StatusBadRequest, map[string]string{"error": "failed to read multipart upload"})
			return
		}
		if part.FormName() == "file" {
			filePart = part
			origFilename = part.FileName()
			partContentType = part.Header.Get("Content-Type")
			break
		}
		_ = part.Close()
	}
	if filePart == nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "missing 'file' part in multipart form"})
		return
	}
	defer filePart.Close()

	photo, err := h.PhotoService.UploadPhoto(r.Context(), userID, albumID, filePart, partContentType, origFilename)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			respondError(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("upload exceeds %d MB limit", maxBytes>>20)})
			return
		}
		if errors.Is(err, service.ErrUnsupportedImageType) {
			respondError(w, http.StatusUnsupportedMediaType, map[string]string{"error": err.Error()})
			return
		}
		if errors.Is(err, service.ErrDuplicatePhoto) && photo != nil {
			respondJSON(w, http.StatusConflict, map[string]interface{}{
				"error":             "duplicate photo already exists",
				"existing_photo_id": photo.ID,
				"url":               "/api/v1/photos/" + photo.ID.String(),
			})
			return
		}
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to store media"})
		return
	}
	// Automatically detect + tag faces in the background (OOM-safe for videos). Non-blocking.
	if h.FaceService != nil && !service.IsVideoMIME(partContentType) {
		go func() {
			if _, err := h.FaceService.AutotagPhoto(context.Background(), userID, photo.ID); err != nil {
				log.Printf("autotag failed for photo %s: %v", photo.ID, err)
			}
		}()
	}
	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"id":         photo.ID,
		"album_id":   photo.AlbumID,
		"file_path":  photo.FilePath,
		"metadata":   photo.Metadata,
		"created_at": photo.CreatedAt,
		"url":        "/api/v1/photos/" + photo.ID.String(),
	})
}

// --- Resumable Chunked Upload Handlers (for large mobile video uploads) ---

// CreateUploadSessionHandler starts a resumable upload session into an album.
func (h *Handler) CreateUploadSessionHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		AlbumID     string `json:"album_id"`
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		TotalSize   int64  `json:"total_size"`
		SHA256      string `json:"sha256"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	albumID, err := uuid.Parse(strings.TrimSpace(req.AlbumID))
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album_id"})
		return
	}
	if req.TotalSize < 0 || (h.maxUploadLimit() > 0 && req.TotalSize > h.maxUploadLimit()) {
		respondError(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("total_size exceeds %d MB limit", h.maxUploadLimit()>>20)})
		return
	}
	albums, err := h.AlbumService.GetAlbumsByUserID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to load albums"})
		return
	}
	owned := false
	for _, a := range albums {
		if a.ID == albumID {
			owned = true
			break
		}
	}
	if !owned {
		respondError(w, http.StatusNotFound, map[string]string{"error": "album not found"})
		return
	}

	sess, existing, err := h.PhotoService.CreateUploadSession(r.Context(), userID, albumID, req.Filename, req.ContentType, req.TotalSize, req.SHA256)
	if err != nil {
		if errors.Is(err, service.ErrDuplicatePhoto) && existing != nil {
			respondJSON(w, http.StatusConflict, map[string]interface{}{
				"error":             "duplicate media already exists",
				"existing_photo_id": existing.ID,
				"url":               "/api/v1/photos/" + existing.ID.String(),
			})
			return
		}
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to create upload session"})
		return
	}
	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"upload_id":      sess.ID,
		"album_id":       sess.AlbumID,
		"filename":       sess.Filename,
		"total_size":     sess.TotalSize,
		"uploaded_bytes": sess.UploadedBytes,
		"chunk_size":     8 << 20, // recommended 8 MB chunk size
		"status":         sess.Status,
	})
}

// GetUploadSessionHandler returns the current byte offset for a resumable upload.
func (h *Handler) GetUploadSessionHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	uploadID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid upload_id"})
		return
	}
	sess, err := h.PhotoService.GetUploadSession(r.Context(), userID, uploadID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "upload session not found"})
		return
	}
	respondJSON(w, http.StatusOK, sess)
}

// AppendUploadChunkHandler appends a binary chunk to an active resumable upload.
// Accepts offset via `?offset=<bytes>` query param, `Upload-Offset` header, or `Content-Range: bytes <start>-<end>/<total>`.
func (h *Handler) AppendUploadChunkHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	uploadID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid upload_id"})
		return
	}
	offset, ok := parseChunkOffset(r)
	if !ok {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "missing or invalid chunk offset (use ?offset=, Upload-Offset, or Content-Range)"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<20) // up to 128 MB per chunk request
	sess, err := h.PhotoService.AppendUploadChunk(r.Context(), userID, uploadID, offset, r.Body, h.maxUploadLimit())
	if err != nil {
		if errors.Is(err, service.ErrUploadSessionNotFound) {
			respondError(w, http.StatusNotFound, map[string]string{"error": "upload session not found"})
			return
		}
		if errors.Is(err, service.ErrChunkOffsetMismatch) && sess != nil {
			respondJSON(w, http.StatusConflict, map[string]interface{}{
				"error":          "chunk offset mismatch",
				"uploaded_bytes": sess.UploadedBytes,
			})
			return
		}
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, sess)
}

func parseChunkOffset(r *http.Request) (int64, bool) {
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		return v, err == nil && v >= 0
	}
	if raw := strings.TrimSpace(r.Header.Get("Upload-Offset")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		return v, err == nil && v >= 0
	}
	if cr := strings.TrimSpace(r.Header.Get("Content-Range")); strings.HasPrefix(strings.ToLower(cr), "bytes ") {
		rangeSpec := strings.TrimSpace(cr[6:])
		slashParts := strings.SplitN(rangeSpec, "/", 2)
		dashParts := strings.SplitN(slashParts[0], "-", 2)
		if len(dashParts) == 2 {
			v, err := strconv.ParseInt(strings.TrimSpace(dashParts[0]), 10, 64)
			return v, err == nil && v >= 0
		}
	}
	return 0, false
}

// CompleteUploadSessionHandler finalizes a resumable upload into the target album.
func (h *Handler) CompleteUploadSessionHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	uploadID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid upload_id"})
		return
	}
	photo, err := h.PhotoService.CompleteUploadSession(r.Context(), userID, uploadID)
	if err != nil {
		if errors.Is(err, service.ErrUploadSessionNotFound) {
			respondError(w, http.StatusNotFound, map[string]string{"error": "upload session not found"})
			return
		}
		if errors.Is(err, service.ErrUnsupportedImageType) {
			respondError(w, http.StatusUnsupportedMediaType, map[string]string{"error": err.Error()})
			return
		}
		if errors.Is(err, service.ErrDuplicatePhoto) && photo != nil {
			respondJSON(w, http.StatusConflict, map[string]interface{}{
				"error":             "duplicate media already exists",
				"existing_photo_id": photo.ID,
				"url":               "/api/v1/photos/" + photo.ID.String(),
			})
			return
		}
		if errors.Is(err, service.ErrChunkOffsetMismatch) {
			respondError(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		respondError(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if h.FaceService != nil {
		go func() {
			if _, err := h.FaceService.AutotagPhoto(context.Background(), userID, photo.ID); err != nil {
				log.Printf("autotag failed for completed upload %s: %v", photo.ID, err)
			}
		}()
	}
	respondJSON(w, http.StatusCreated, map[string]interface{}{
		"id":         photo.ID,
		"album_id":   photo.AlbumID,
		"file_path":  photo.FilePath,
		"metadata":   photo.Metadata,
		"created_at": photo.CreatedAt,
		"url":        "/api/v1/photos/" + photo.ID.String(),
	})
}

// AbortUploadSessionHandler cancels and cleans up a chunked upload session.
func (h *Handler) AbortUploadSessionHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	uploadID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid upload_id"})
		return
	}
	_ = h.PhotoService.AbortUploadSession(r.Context(), userID, uploadID)
	w.WriteHeader(http.StatusNoContent)
}

// ListPhotosHandler returns all photos in an album.
func (h *Handler) ListPhotosHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	albumID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album id"})
		return
	}
	if h.AlbumService != nil {
		if _, err := h.AlbumService.GetAlbumByIDForUser(r.Context(), albumID, userID); err != nil {
			respondError(w, http.StatusNotFound, map[string]string{"error": "album not found"})
			return
		}
	}
	photos, err := h.PhotoService.GetPhotosByAlbumID(r.Context(), albumID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to retrieve photos"})
		return
	}
	// Attach a serving URL to each photo and apply optional pagination.
	for _, p := range photos {
		if p.Metadata == nil {
			p.Metadata = map[string]interface{}{}
		}
		p.Metadata["url"] = "/api/v1/photos/" + p.ID.String()
	}
	respondJSON(w, http.StatusOK, paginatePhotos(photos, r))
}

// authenticatePhotoRequest extracts the user ID from either an
// "Authorization: Bearer" header or a ?token= query param (the latter so that
// <img> tags can load images), validating the JWT against the Vault secret.
// Returns the authenticated user ID or an error.
func authenticatePhotoRequest(h *Handler, r *http.Request) (uuid.UUID, error) {
	tokenString := ""
	fromQuery := false
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		tokenString = strings.TrimPrefix(auth, "Bearer ")
	} else if t := r.URL.Query().Get("token"); t != "" {
		tokenString = t
		fromQuery = true
	}
	if tokenString == "" {
		return uuid.Nil, errors.New("missing or malformed authorization header")
	}
	claims := &TokenClaims{}
	jwtSecret, err := h.getJWTSecret(r.Context())
	if err != nil {
		return uuid.Nil, fmt.Errorf("cannot authenticate: secret unavailable from Vault")
	}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, http.ErrHandlerTimeout
		}
		return []byte(jwtSecret), nil
	})
	if err != nil || !token.Valid {
		return uuid.Nil, errors.New("invalid or expired token")
	}
	// Query-string URL tokens must be media-scoped only; never accept full session JWTs in URLs.
	if fromQuery && claims.Scope != "media" {
		return uuid.Nil, errors.New("media-scoped token required for URL authentication")
	}
	if h != nil && h.AI != nil && h.AI.IsTokenRevoked(r.Context(), tokenString) {
		return uuid.Nil, errors.New("token has been revoked")
	}
	return claims.UserID, nil
}

// GetPhotoHandler serves a stored photo's bytes. Auth is accepted either via
// the Authorization header (for fetch) or a ?token= query param (for <img> tags,
// which cannot set headers). The token is validated the same way as the rest
// of the API.
func (h *Handler) GetPhotoHandler(w http.ResponseWriter, r *http.Request) {
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}

	userID, err := authenticatePhotoRequest(h, r)
	if err != nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	photo, err := h.PhotoService.GetPhotoByID(r.Context(), photoID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found"})
		return
	}
	// Ownership check: photo must belong to the authenticated user.
	if photo.UserID != userID {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found"})
		return
	}

	h.servePhotoFile(w, r, photo, r.URL.Query().Get("size"))
}

func (h *Handler) servePhotoFile(w http.ResponseWriter, r *http.Request, photo *domain.Photo, size string) {
	if h.Storage == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "storage unavailable"})
		return
	}
	fullPath, err := h.Storage.Resolve(photo.FilePath)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo file not found"})
		return
	}
	contentType := "application/octet-stream"
	if ct, ok := photo.Metadata["content_type"].(string); ok && isSafeServedImageMIME(ct) {
		contentType = strings.ToLower(strings.TrimSpace(ct))
	}
	servePath := fullPath
	if size == "thumb" {
		if thumbPath, terr := h.Storage.EnsureThumbnail(photo.ID, fullPath); terr == nil {
			servePath = thumbPath
			contentType = "image/jpeg"
		}
	}
	if contentType == "application/octet-stream" {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	// Let http.ServeFile handle Content-Length and HTTP Range (206 Partial Content) for video seeking.
	http.ServeFile(w, r, servePath)
}

func isSafeServedImageMIME(ct string) bool {
	switch strings.ToLower(strings.TrimSpace(ct)) {
	case "image/jpeg", "image/png", "image/webp", "image/gif",
		"video/mp4", "video/quicktime", "video/webm", "video/x-matroska", "video/3gpp", "video/x-msvideo":
		return true
	default:
		return false
	}
}

// --- People & Tags Handlers ---

// ListPeopleHandler returns the user's people directory.
func (h *Handler) ListPeopleHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	people, err := h.PersonService.ListPeople(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list people"})
		return
	}
	respondJSON(w, http.StatusOK, people)
}

// CreatePersonHandler adds a person to the directory.
func (h *Handler) CreatePersonHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	person, err := h.PersonService.CreatePerson(r.Context(), userID, req.Name)
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusCreated, person)
}

// DeletePersonHandler removes a person (and their tags cascade).
func (h *Handler) DeletePersonHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person id"})
		return
	}
	if err := h.PersonService.DeletePerson(r.Context(), id, userID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "person not found"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListTagsForPhotoHandler returns all people tagged on a photo.
func (h *Handler) ListTagsForPhotoHandler(w http.ResponseWriter, r *http.Request) {
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	// Auth via header or ?token= so the viewer <img>/JS can fetch tags.
	userID, err := authenticatePhotoRequest(h, r)
	if err != nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	// Ownership: ensure the photo belongs to the user.
	photo, err := h.PhotoService.GetPhotoByID(r.Context(), photoID)
	if err != nil || photo.UserID != userID {
		respondError(w, http.StatusNotFound, map[string]string{"error": "photo not found"})
		return
	}
	tags, err := h.PhotoTagService.ListTagsForPhoto(r.Context(), photoID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list tags"})
		return
	}
	respondJSON(w, http.StatusOK, tags)
}

// AddTagHandler tags a person on a photo. Body: {person_id, x?, y?, w?, h?}.
func (h *Handler) AddTagHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	photoID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid photo id"})
		return
	}
	var req struct {
		PersonID uuid.UUID `json:"person_id"`
		X        *float64  `json:"x"`
		Y        *float64  `json:"y"`
		W        *float64  `json:"w"`
		H        *float64  `json:"h"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	if req.PersonID == uuid.Nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "person_id is required"})
		return
	}
	var box *[4]float64
	if req.X != nil || req.Y != nil || req.W != nil || req.H != nil {
		x, y, w, h := 0.0, 0.0, 0.0, 0.0
		if req.X != nil {
			x = *req.X
		}
		if req.Y != nil {
			y = *req.Y
		}
		if req.W != nil {
			w = *req.W
		}
		if req.H != nil {
			h = *req.H
		}
		box = &[4]float64{x, y, w, h}
	}
	tag, err := h.PhotoTagService.TagPhoto(r.Context(), userID, photoID, req.PersonID, box)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "could not tag photo"})
		return
	}
	// Bootstrap the reference library from a manual box-tag: harvest the tagged
	// face so future photos auto-identify this person. Best-effort, non-blocking.
	if box != nil && h.FaceService != nil {
		go func() {
			if err := h.FaceService.HarvestReference(context.Background(), userID, photoID, req.PersonID, box); err != nil {
				log.Printf("face harvest failed for photo %s person %s: %v", photoID, req.PersonID, err)
			}
		}()
	}
	respondJSON(w, http.StatusCreated, tag)
}

// DeleteTagHandler removes a tag.
func (h *Handler) DeleteTagHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid tag id"})
		return
	}
	if err := h.PhotoTagService.DeleteTag(r.Context(), id, userID); err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "tag not found"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PhotosByPersonHandler returns every photo a person is tagged in, across all albums.
func (h *Handler) PhotosByPersonHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	personID, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid person id"})
		return
	}
	// Verify the person belongs to the user.
	if _, err := h.PersonService.ListPeople(r.Context(), userID); err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to list people"})
		return
	}
	photos, err := h.PhotoTagService.PhotosByPerson(r.Context(), personID, userID)
	if err != nil {
		respondError(w, http.StatusNotFound, map[string]string{"error": "person not found"})
		return
	}
	// Enrich with serving URLs and full metadata/status/favorite state.
	out := make([]map[string]interface{}, 0, len(photos))
	for _, ph := range photos {
		meta := ph.Metadata
		if meta == nil {
			meta = map[string]interface{}{}
		}
		out = append(out, map[string]interface{}{
			"id":          ph.ID,
			"album_id":    ph.AlbumID,
			"file_path":   ph.FilePath,
			"metadata":    meta,
			"status":      ph.Status,
			"is_favorite": ph.IsFavorite,
			"created_at":  ph.CreatedAt,
			"url":         "/api/v1/photos/" + ph.ID.String(),
		})
	}
	respondJSON(w, http.StatusOK, out)
}

// validateRegister enforces required fields, a basic email format, and a
// minimum password length. Returns an error message (HTTP 400) when invalid.
func validateRegister(req domain.RegisterRequest) error {
	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(req.Email)

	if username == "" {
		return fmt.Errorf("username is required")
	}
	if len(username) < 3 || len(username) > 64 {
		return fmt.Errorf("username must be between 3 and 64 characters")
	}
	if email == "" {
		return fmt.Errorf("email is required")
	}
	if len(email) > 254 || !emailValid(email) {
		return fmt.Errorf("email is not valid")
	}
	if len(req.Password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	return nil
}

// emailValid performs a lightweight structural check (local@domain.tld) without
// pulling in a heavy validation dependency.
func emailValid(email string) bool {
	at := strings.LastIndex(email, "@")
	if at <= 0 || at == len(email)-1 {
		return false
	}
	local, domain := email[:at], email[at+1:]
	if strings.ContainsAny(local, " @") || strings.ContainsAny(domain, " @") {
		return false
	}
	if strings.Count(domain, ".") < 1 {
		return false
	}
	dot := strings.LastIndex(domain, ".")
	if dot <= 0 || dot == len(domain)-1 {
		return false
	}
	return true
}

// LoginHandler handles user login, returning session JWT and scoped media JWT.
func (h *Handler) LoginHandler(w http.ResponseWriter, r *http.Request) {
	var req domain.AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	token, mediaToken, err := h.AuthService.LoginUserWithMedia(r.Context(), req.Username, req.Password)
	if err != nil || token == "" {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"token":       token,
		"media_token": mediaToken,
	})
}

// MediaTokenHandler issues a fresh 1h media-only JWT for the authenticated user.
func (h *Handler) MediaTokenHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	tok, err := service.JWTGenerateMediaToken(userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to issue media token"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"media_token": tok})
}

// LogoutHandler revokes the active Bearer JWT in Redis so signed-out tokens cannot be replayed.
func (h *Handler) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	authHeader := r.Header.Get("Authorization")
	tokenString := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	if tokenString != "" && h.AI != nil {
		ttl := 24 * time.Hour
		claims := &TokenClaims{}
		if secret, err := h.getJWTSecret(r.Context()); err == nil {
			if tok, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (interface{}, error) {
				return []byte(secret), nil
			}); err == nil && tok.Valid && claims.ExpiresAt != nil {
				if rem := time.Until(claims.ExpiresAt.Time); rem > 0 {
					ttl = rem
				}
			}
		}
		h.AI.RevokeToken(r.Context(), tokenString, ttl)
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Album Handlers ---\n
// GetAlbumsHandler retrieves all albums for the authenticated user.\n
func (h *Handler) GetAlbumsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	albums, err := h.AlbumService.GetAlbumsByUserID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to retrieve albums"})
		return
	}
	if h.Scanner != nil && h.Scanner.NeedsLegacyScansReconcile(albums) {
		if changed, rerr := h.Scanner.ReconcileScansAlbum(r.Context(), userID); rerr == nil && changed {
			if refreshed, lerr := h.AlbumService.GetAlbumsByUserID(r.Context(), userID); lerr == nil {
				albums = refreshed
			}
		}
	}

	respondJSON(w, http.StatusOK, albums)
}

// CreateAlbumHandler creates a new album for the authenticated user.\n
func (h *Handler) CreateAlbumHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	album, err := h.AlbumService.CreateAlbum(r.Context(), userID, req.Title, req.Description)
	if err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to create album"})
		return
	}

	respondJSON(w, http.StatusCreated, album)
}

// UpdateAlbumHandler updates an existing album. Requires ID in path.\n
func (h *Handler) UpdateAlbumHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	vars := mux.Vars(r)
	albumID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album ID"})
		return
	}

	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	album, err := h.AlbumService.UpdateAlbum(r.Context(), albumID, userID, req.Title, req.Description)
	if err != nil {
		if err.Error() == "unauthorized access" {
			respondError(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		if strings.Contains(err.Error(), "not found") {
			respondError(w, http.StatusNotFound, map[string]string{"error": "album not found"})
			return
		}
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to update album"})
		return
	}

	respondJSON(w, http.StatusOK, album)
}

// DeleteAlbumHandler deletes an album. Requires ID in path.\n
func (h *Handler) DeleteAlbumHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	vars := mux.Vars(r)
	albumID, err := uuid.Parse(vars["id"])
	if err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid album ID"})
		return
	}

	if err := h.AlbumService.DeleteAlbum(r.Context(), albumID, userID); err != nil {
		if err.Error() == "unauthorized access" {
			respondError(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		if strings.Contains(err.Error(), "not found") {
			respondError(w, http.StatusNotFound, map[string]string{"error": "album not found"})
			return
		}
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to delete album"})
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{"message": "album deleted successfully"})
}

// --- Response helpers ---\n
// respondJSON sends a standard JSON response with the given status code and data.\n
func respondJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

// respondError sends a standardized error JSON response.\n
func respondError(w http.ResponseWriter, status int, errData map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(errData)
}

// fileSize returns the size of the file at path in bytes, or 0 if it cannot be
// read (the caller already verified existence via SafePath).
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}
