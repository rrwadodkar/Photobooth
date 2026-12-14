package domain

import (
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
)

type User struct {
	ID            uuid.UUID `json:"id"`
	Username      string    `json:"username"`
	Email         string    `json:"email"`
	Password      string    `json:"-"`
	PasswordHash  string    `json:"-"`
	IsActive      bool      `json:"is_active"`
	LibraryFolder string    `json:"library_folder"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type Album struct {
	ID          uuid.UUID `json:"id"`
	UserID      uuid.UUID `json:"user_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Photo struct {
	ID         uuid.UUID              `json:"id"`
	UserID     uuid.UUID              `json:"user_id"`
	AlbumID    *uuid.UUID             `json:"album_id"`
	FilePath   string                 `json:"file_path"`
	FileHash   string                 `json:"file_hash,omitempty"`
	Metadata   map[string]interface{} `json:"metadata"`
	Status     string                 `json:"status"` // "pending", "processing", "completed", "failed"
	IsFavorite bool                   `json:"is_favorite"`
	SpamStatus string                 `json:"spam_status,omitempty"` // "", "spam", "not_spam"
	SpamReason string                 `json:"spam_reason,omitempty"` // e.g. "no_faces", "meme", "screenshot"
	DeletedAt  *time.Time             `json:"deleted_at,omitempty"`
	CreatedAt  time.Time              `json:"created_at"`
	UpdatedAt  time.Time              `json:"updated_at"`
}

// SpamScanRow holds aggregated signals used to classify a photo into or out of Spam.
type SpamScanRow struct {
	Photo       *Photo
	FaceScanned bool
	FaceCount   int
	TagCount    int
}

// UploadSession tracks a resumable chunked upload (used for large videos and mobile sync).
type UploadSession struct {
	ID             uuid.UUID `json:"upload_id"`
	UserID         uuid.UUID `json:"user_id"`
	AlbumID        uuid.UUID `json:"album_id"`
	Filename       string    `json:"filename"`
	ContentType    string    `json:"content_type,omitempty"`
	TotalSize      int64     `json:"total_size"`
	UploadedBytes  int64     `json:"uploaded_bytes"`
	ExpectedSHA256 string    `json:"expected_sha256,omitempty"`
	TempPath       string    `json:"-"`
	Status         string    `json:"status"` // "uploading", "completed"
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Trip links a user-chosen date range to an automatically populated album.
type Trip struct {
	ID           uuid.UUID  `json:"id"`
	UserID       uuid.UUID  `json:"user_id"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	StartDate    string     `json:"start_date"`
	EndDate      string     `json:"end_date"`
	AlbumID      *uuid.UUID `json:"album_id,omitempty"`
	PhotoCount   int        `json:"photo_count"`
	CoverPhotoID *uuid.UUID `json:"cover_photo_id,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type AuthRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type RegisterRequest struct {
	Username string `json:"username" binding:"required"`
	Email    string `json:"email" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type MessageQueue interface {
	PublishUserCredentialsCheck(userID uuid.UUID, username string) error
}

// TokenClaims extends JWT RegisteredClaims with a custom UserID and optional Scope ("media" or "").
type TokenClaims struct {
	UserID uuid.UUID `json:"user_id"`
	Scope  string    `json:"scope,omitempty"`
	jwt.RegisteredClaims
}

// Person is a person a user can tag in photos.
type Person struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// PhotoTag links a person to a region (or the whole photo) of a photo.
type PhotoTag struct {
	ID        uuid.UUID `json:"id"`
	PhotoID   uuid.UUID `json:"photo_id"`
	PersonID  uuid.UUID `json:"person_id"`
	UserID    uuid.UUID `json:"user_id"`
	X         *float64  `json:"x,omitempty"`
	Y         *float64  `json:"y,omitempty"`
	W         *float64  `json:"w,omitempty"`
	H         *float64  `json:"h,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	// Joined fields (populated on read).
	Person   *Person `json:"person,omitempty"`
	PhotoURL string  `json:"photo_url,omitempty"`
}

// PersonFace is an enrolled reference face embedding for a person.
type PersonFace struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	PersonID  uuid.UUID `json:"person_id"`
	Embedding []float64 `json:"embedding"`
	CreatedAt time.Time `json:"created_at"`
}

// DetectedFace is a face auto-detected in a photo, with its embedding and the
// best-matching person (nil when unidentified, for one-click assign).
type DetectedFace struct {
	ID        uuid.UUID  `json:"id"`
	PhotoID   uuid.UUID  `json:"photo_id"`
	UserID    uuid.UUID  `json:"user_id"`
	Embedding []float64  `json:"-"`
	X         float64    `json:"x"`
	Y         float64    `json:"y"`
	W         float64    `json:"w"`
	H         float64    `json:"h"`
	Score     *float64   `json:"score"`
	PersonID  *uuid.UUID `json:"person_id,omitempty"`
	Person    *Person    `json:"person,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// Detection is one face returned by the worker's detect_faces task.
type ScanJob struct {
	ID            uuid.UUID  `json:"id"`
	UserID        uuid.UUID  `json:"user_id"`
	Root          string     `json:"root"`
	Active        bool       `json:"active"`
	Status        string     `json:"status"` // "queued", "running", "completed", "failed"
	StartedAt     time.Time  `json:"started_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	FinishedAt    *time.Time `json:"finished_at,omitempty"`
	Total         int        `json:"total"`
	Seen          int        `json:"seen"`
	Indexed       int        `json:"indexed"`
	Skipped       int        `json:"skipped"`
	Failed        int        `json:"failed"`
	CurrentPath   string     `json:"current_path"`
	CurrentFolder string     `json:"current_folder"`
	LastError     string     `json:"last_error"`
	Revision      int64      `json:"revision"`
}

type ScanResult struct {
	JobID          uuid.UUID `json:"job_id"`
	Status         string    `json:"status"`
	Total          int       `json:"total,omitempty"`
	Seen           int       `json:"seen,omitempty"`
	Indexed        int       `json:"indexed,omitempty"`
	Skipped        int       `json:"skipped,omitempty"`
	Failed         int       `json:"failed,omitempty"`
	AlreadyRunning bool      `json:"already_running,omitempty"`
}

// AlbumShare represents a public read-only link for an album.
type AlbumShare struct {
	ID        uuid.UUID  `json:"id"`
	AlbumID   uuid.UUID  `json:"album_id"`
	UserID    uuid.UUID  `json:"user_id"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// FaceCluster groups unidentified detected faces that appear to belong to the same person.
type FaceCluster struct {
	ID         string          `json:"id"`
	Count      int             `json:"count"`
	SampleFace *DetectedFace   `json:"sample_face"`
	Faces      []*DetectedFace `json:"faces"`
}

// PhotoSearchFilter defines server-side query filters for photos.
type PhotoSearchFilter struct {
	Query     string
	PersonID  *uuid.UUID
	AlbumID   *uuid.UUID
	Favorites bool
	From      *time.Time
	To        *time.Time
}

// AISettings stores per-user local vision inference configuration.
type AISettings struct {
	UserID            uuid.UUID `json:"user_id"`
	Provider          string    `json:"provider"`
	BaseURL           string    `json:"base_url"`
	Model             string    `json:"model"`
	APIKey            string    `json:"-"`
	HasAPIKey         bool      `json:"has_api_key"`
	FallbackProviders []string  `json:"fallback_providers"`
	TimeoutSeconds    int       `json:"timeout_seconds"`
	MaxTokens         int       `json:"max_tokens"`
	MaxTagsLimit      int       `json:"max_tags_limit"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// MemoryVideo represents an auto-generated or custom highlight video reel.
type MemoryVideo struct {
	ID              uuid.UUID   `json:"id"`
	UserID          uuid.UUID   `json:"user_id"`
	Title           string      `json:"title"`
	Subtitle        string      `json:"subtitle"`
	Theme           string      `json:"theme"`
	SourceType      string      `json:"source_type"`
	SourceID        string      `json:"source_id"`
	PhotoIDs        []uuid.UUID `json:"photo_ids"`
	CoverPhotoID    *uuid.UUID  `json:"cover_photo_id,omitempty"`
	DurationSeconds float64     `json:"duration_seconds"`
	VideoPath       string      `json:"-"`
	VideoURL        string      `json:"video_url,omitempty"`
	Status          string      `json:"status"` // "queued", "rendering", "completed", "failed"
	ErrorMessage    string      `json:"error_message,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// MemorySuggestion is an auto-curated memory reel candidate derived from the user's library.
type MemorySuggestion struct {
	Key          string      `json:"key"`
	Title        string      `json:"title"`
	Subtitle     string      `json:"subtitle"`
	SourceType   string      `json:"source_type"`
	SourceID     string      `json:"source_id"`
	PhotoCount   int         `json:"photo_count"`
	CoverPhotoID uuid.UUID   `json:"cover_photo_id"`
	PhotoIDs     []uuid.UUID `json:"photo_ids"`
	DefaultTheme string      `json:"default_theme"`
}

// Family groups related people so users can browse all photos where any member is tagged.
type Family struct {
	ID          uuid.UUID   `json:"id"`
	UserID      uuid.UUID   `json:"user_id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	MemberIDs   []uuid.UUID `json:"member_ids"`
	Members     []*Person   `json:"members"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// FamilyGroup groups multiple families together so users can view photos across extended households.
type FamilyGroup struct {
	ID          uuid.UUID   `json:"id"`
	UserID      uuid.UUID   `json:"user_id"`
	Name        string      `json:"name"`
	Description string      `json:"description"`
	FamilyIDs   []uuid.UUID `json:"family_ids"`
	Families    []*Family   `json:"families"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}
