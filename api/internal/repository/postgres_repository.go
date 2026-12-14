package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"photobooth-api/internal/domain"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// PostgresRepository implements the Repository interface using PostgreSQL.
type PostgresRepository struct {
	db *sql.DB
}

var _ Repository = (*PostgresRepository)(nil)

// NewPostgresRepository creates a new PostgresRepository with the given database connection.
func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

// --- User Methods Implementation ---

const userSelectCols = `id, username, email, password_hash, is_active, COALESCE(library_folder, ''), created_at, updated_at`

func scanUser(row *sql.Row) (*domain.User, error) {
	var user domain.User
	var passwordHash []byte
	err := row.Scan(
		&user.ID, &user.Username, &user.Email, &passwordHash,
		&user.IsActive, &user.LibraryFolder, &user.CreatedAt, &user.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	user.PasswordHash = string(passwordHash)
	return &user, nil
}

func (p *PostgresRepository) GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	const q = `SELECT ` + userSelectCols + ` FROM users WHERE id = $1`
	user, err := scanUser(p.db.QueryRowContext(ctx, q, id))
	if err != nil {
		return nil, fmt.Errorf("get user %q: %w", id, err)
	}
	return user, nil
}

func (p *PostgresRepository) GetUserByUsername(ctx context.Context, username string) (*domain.User, error) {
	const q = `SELECT ` + userSelectCols + ` FROM users WHERE username = $1`
	user, err := scanUser(p.db.QueryRowContext(ctx, q, username))
	if err != nil {
		return nil, fmt.Errorf("get user by username %q: %w", username, err)
	}
	return user, nil
}

// GetUserByLogin looks up a user by exact username, case-insensitive username,
// or case-insensitive email. Used by login so users can sign in with either.
func (p *PostgresRepository) GetUserByLogin(ctx context.Context, identifier string) (*domain.User, error) {
	identifier = strings.TrimSpace(identifier)
	const q = `SELECT ` + userSelectCols + `
			FROM users
			WHERE username = $1
			   OR LOWER(username) = LOWER($1)
			   OR LOWER(email) = LOWER($1)
			LIMIT 1`
	user, err := scanUser(p.db.QueryRowContext(ctx, q, identifier))
	if err != nil {
		return nil, fmt.Errorf("get user by login %q: %w", identifier, err)
	}
	return user, nil
}

func (p *PostgresRepository) UpdateUserLibraryFolder(ctx context.Context, userID uuid.UUID, folder string) error {
	const q = `UPDATE users SET library_folder = $2, updated_at = NOW() WHERE id = $1`
	res, err := p.db.ExecContext(ctx, q, userID, folder)
	if err != nil {
		return fmt.Errorf("update library folder: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("user %q not found", userID)
	}
	return nil
}

func (p *PostgresRepository) CreateUser(ctx context.Context, user *domain.User) error {
	const q = `INSERT INTO users (id, username, email, password_hash, is_active, library_folder, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	_, err := p.db.ExecContext(ctx, q, user.ID, user.Username, user.Email, user.PasswordHash, user.IsActive, user.LibraryFolder, user.CreatedAt, user.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create user %q: %w", user.Username, err)
	}
	return nil
}

// --- Album Methods Implementation ---

func (p *PostgresRepository) GetAlbumByID(ctx context.Context, albumID uuid.UUID) (*domain.Album, error) {
	const q = `SELECT id, user_id, title, description, created_at, updated_at FROM albums WHERE id = $1`
	row := p.db.QueryRowContext(ctx, q, albumID)

	var album domain.Album
	err := row.Scan(&album.ID, &album.UserID, &album.Title, &album.Description, &album.CreatedAt, &album.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("get album %q: %w", albumID, err)
	}
	return &album, nil
}

func (p *PostgresRepository) CreateAlbum(ctx context.Context, album *domain.Album) error {
	const q = `INSERT INTO albums (id, user_id, title, description, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`
	err := p.db.QueryRowContext(ctx, q, album.ID, album.UserID, album.Title, album.Description, album.CreatedAt, album.UpdatedAt).Scan(&album.ID)
	if err != nil {
		return fmt.Errorf("create album for user %q: %w", album.UserID, err)
	}
	return nil
}

func (p *PostgresRepository) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
	const q = `SELECT id, user_id, title, description, created_at, updated_at FROM albums WHERE user_id = $1 ORDER BY created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("get albums for user %q: %w", userID, err)
	}
	defer rows.Close()

	albums := make([]*domain.Album, 0)
	for rows.Next() {
		var a domain.Album
		if err := rows.Scan(&a.ID, &a.UserID, &a.Title, &a.Description, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan album row: %w", err)
		}
		albums = append(albums, &a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate album rows: %w", err)
	}
	return albums, nil
}

func (p *PostgresRepository) DeleteAlbum(ctx context.Context, albumID uuid.UUID, userID uuid.UUID) error {
	const q = `DELETE FROM albums WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, albumID, userID)
	if err != nil {
		return fmt.Errorf("delete album %q: %w", albumID, err)
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("album %q not found for user %q", albumID, userID)
	}
	return nil
}

func (p *PostgresRepository) UpdateAlbum(ctx context.Context, album *domain.Album) error {
	const q = `UPDATE albums SET title=$2, description=$3, updated_at=$4 WHERE id=$1 AND user_id=$5`
	_, err := p.db.ExecContext(ctx, q, album.ID, album.Title, album.Description, album.UpdatedAt, album.UserID)
	if err != nil {
		return fmt.Errorf("update album %q: %w", album.ID, err)
	}
	return nil
}

const photoSelectCols = `id, user_id, album_id, file_path, COALESCE(file_hash, ''), metadata, status, is_favorite, COALESCE(spam_status, ''), COALESCE(spam_reason, ''), deleted_at, created_at, updated_at`

func scanPhoto(scan func(...interface{}) error) (*domain.Photo, error) {
	var (
		photo     domain.Photo
		metadata  []byte
		deletedAt sql.NullTime
	)
	if err := scan(
		&photo.ID, &photo.UserID, &photo.AlbumID, &photo.FilePath, &photo.FileHash,
		&metadata, &photo.Status, &photo.IsFavorite, &photo.SpamStatus, &photo.SpamReason, &deletedAt, &photo.CreatedAt, &photo.UpdatedAt,
	); err != nil {
		return nil, err
	}
	if deletedAt.Valid {
		t := deletedAt.Time
		photo.DeletedAt = &t
	}
	if len(metadata) > 0 {
		_ = json.Unmarshal(metadata, &photo.Metadata)
	}
	if photo.Metadata == nil {
		photo.Metadata = map[string]interface{}{}
	}
	return &photo, nil
}

func scanPhotoRows(rows *sql.Rows) ([]*domain.Photo, error) {
	photos := make([]*domain.Photo, 0)
	for rows.Next() {
		photo, err := scanPhoto(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan photo row: %w", err)
		}
		photos = append(photos, photo)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate photo rows: %w", err)
	}
	return photos, nil
}

// GetPhotosByAlbumID retrieves all active (non-trashed) photos belonging to an album.
func (p *PostgresRepository) GetPhotosByAlbumID(ctx context.Context, albumID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + ` FROM photos WHERE album_id = $1 AND deleted_at IS NULL ORDER BY created_at ASC`
	rows, err := p.db.QueryContext(ctx, q, albumID)
	if err != nil {
		return nil, fmt.Errorf("get photos for album %q: %w", albumID, err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// ListPhotosByUser returns all active (non-trashed) photos belonging to a user across all albums.
func (p *PostgresRepository) ListPhotosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + ` FROM photos WHERE user_id = $1 AND deleted_at IS NULL ORDER BY created_at ASC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("get photos for user %q: %w", userID, err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// CreatePhoto inserts a photo record (metadata + file path + optional hash) into the DB.
func (p *PostgresRepository) CreatePhoto(ctx context.Context, photo *domain.Photo) error {
	const q = `INSERT INTO photos (id, user_id, album_id, file_path, file_hash, metadata, status, is_favorite, spam_status, spam_reason, created_at, updated_at)
	             VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12)`
	var albumID interface{}
	if photo.AlbumID != nil && *photo.AlbumID != uuid.Nil {
		albumID = *photo.AlbumID
	}
	metadata := photo.Metadata
	if metadata == nil {
		metadata = map[string]interface{}{}
	}
	status := photo.Status
	if status == "" {
		status = "pending"
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal photo metadata: %w", err)
	}
	_, err = p.db.ExecContext(ctx, q, photo.ID, photo.UserID, albumID, photo.FilePath, photo.FileHash, metadataJSON, status, photo.IsFavorite, photo.SpamStatus, photo.SpamReason, photo.CreatedAt, photo.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create photo: %w", err)
	}
	return nil
}

// GetPhotoByID retrieves a single photo by ID.
func (p *PostgresRepository) GetPhotoByID(ctx context.Context, id uuid.UUID) (*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + ` FROM photos WHERE id = $1`
	photo, err := scanPhoto(p.db.QueryRowContext(ctx, q, id).Scan)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("photo %q not found", id)
		}
		return nil, fmt.Errorf("get photo %q: %w", id, err)
	}
	return photo, nil
}

// FindPhotoByHash looks up an active photo owned by userID with the given SHA-256 hash.
func (p *PostgresRepository) FindPhotoByHash(ctx context.Context, userID uuid.UUID, fileHash string) (*domain.Photo, error) {
	if fileHash == "" {
		return nil, sql.ErrNoRows
	}
	q := `SELECT ` + photoSelectCols + ` FROM photos WHERE user_id = $1 AND file_hash = $2 AND deleted_at IS NULL LIMIT 1`
	photo, err := scanPhoto(p.db.QueryRowContext(ctx, q, userID, fileHash).Scan)
	if err != nil {
		return nil, err
	}
	return photo, nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ListFilePathsWithPrefix returns distinct recorded photo file_path values
// (including trashed photos) starting with prefix.
func (p *PostgresRepository) ListFilePathsWithPrefix(ctx context.Context, prefix string) ([]string, error) {
	if prefix == "" {
		return nil, nil
	}
	pattern := likeEscaper.Replace(prefix) + "%"
	const q = `SELECT DISTINCT file_path FROM photos WHERE file_path LIKE $1 ESCAPE '\'`
	rows, err := p.db.QueryContext(ctx, q, pattern)
	if err != nil {
		return nil, fmt.Errorf("list file paths with prefix: %w", err)
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var fp string
		if err := rows.Scan(&fp); err != nil {
			return nil, fmt.Errorf("scan file path: %w", err)
		}
		paths = append(paths, fp)
	}
	return paths, rows.Err()
}

// DeletePhoto permanently removes a photo and cascades its tags/detected faces.
func (p *PostgresRepository) DeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM photos WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete photo %q: %w", id, err)
	}
	rowsAffected, _ := res.RowsAffected()
	if rowsAffected == 0 {
		return fmt.Errorf("photo %q not found", id)
	}
	return nil
}

// SoftDeletePhoto moves a photo to the user's trash by setting deleted_at.
func (p *PostgresRepository) SoftDeletePhoto(ctx context.Context, id, userID uuid.UUID) error {
	const q = `UPDATE photos SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("soft-delete photo %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("photo %q not found", id)
	}
	return nil
}

// RestorePhoto clears deleted_at to restore a photo from trash.
func (p *PostgresRepository) RestorePhoto(ctx context.Context, id, userID uuid.UUID) error {
	const q = `UPDATE photos SET deleted_at = NULL, updated_at = NOW() WHERE id = $1 AND user_id = $2 AND deleted_at IS NOT NULL`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("restore photo %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("photo %q not found in trash", id)
	}
	return nil
}

// ListTrashedPhotos returns all soft-deleted photos owned by the user, newest deleted first.
func (p *PostgresRepository) ListTrashedPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + ` FROM photos WHERE user_id = $1 AND deleted_at IS NOT NULL ORDER BY deleted_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list trashed photos: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// DeleteExpiredTrashedPhotos permanently deletes trashed photos older than cutoff and returns them for file cleanup.
func (p *PostgresRepository) DeleteExpiredTrashedPhotos(ctx context.Context, cutoff time.Time) ([]*domain.Photo, error) {
	q := `DELETE FROM photos WHERE deleted_at IS NOT NULL AND deleted_at < $1 RETURNING ` + photoSelectCols
	rows, err := p.db.QueryContext(ctx, q, cutoff)
	if err != nil {
		return nil, fmt.Errorf("purge expired trash: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// SetPhotoFavorite updates the favorite flag for an active photo (and clears any auto-spam flag when favorited).
func (p *PostgresRepository) SetPhotoFavorite(ctx context.Context, id, userID uuid.UUID, favorite bool) error {
	const q = `UPDATE photos
	           SET is_favorite = $3,
	               spam_status = CASE WHEN $3 AND spam_status = 'spam' THEN '' ELSE spam_status END,
	               spam_reason = CASE WHEN $3 AND spam_status = 'spam' THEN '' ELSE spam_reason END,
	               updated_at = NOW()
	           WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`
	res, err := p.db.ExecContext(ctx, q, id, userID, favorite)
	if err != nil {
		return fmt.Errorf("set favorite for photo %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("photo %q not found", id)
	}
	return nil
}

// MovePhotosToAlbum moves a batch of user-owned photos into target albumID.
func (p *PostgresRepository) MovePhotosToAlbum(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, albumID uuid.UUID) error {
	if len(photoIDs) == 0 {
		return nil
	}
	const q = `UPDATE photos SET album_id = $1, updated_at = NOW() WHERE user_id = $2 AND id = ANY($3) AND deleted_at IS NULL`
	if _, err := p.db.ExecContext(ctx, q, albumID, userID, pq.Array(photoIDs)); err != nil {
		return fmt.Errorf("move photos to album: %w", err)
	}
	return nil
}

// ListPhotosNeedingMetadata returns active photos whose AI/EXIF processing is pending, failed, or stale-processing.
func (p *PostgresRepository) ListPhotosNeedingMetadata(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + ` FROM photos WHERE user_id = $1 AND deleted_at IS NULL AND (status IN ('pending', 'failed') OR (status = 'processing' AND updated_at < NOW() - INTERVAL '5 minutes')) ORDER BY created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list photos needing metadata: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// ListPhotosNeedingMetadataBatch returns up to limit active photos across the
// library that still need AI/EXIF metadata processing, prioritizing fresh pending
// items before retrying previously failed ones after a 10-minute cooldown.
func (p *PostgresRepository) ListPhotosNeedingMetadataBatch(ctx context.Context, limit int) ([]*domain.Photo, error) {
	if limit <= 0 {
		limit = 2
	}
	q := `SELECT ` + photoSelectCols + `
	      FROM photos
	      WHERE deleted_at IS NULL
	        AND (
	          status = 'pending'
	          OR (status = 'processing' AND updated_at < NOW() - INTERVAL '5 minutes')
	          OR (status = 'failed' AND updated_at < NOW() - INTERVAL '10 minutes')
	          OR (
	            status = 'completed'
	            AND COALESCE(metadata->>'description', '') = ''
	            AND CASE WHEN jsonb_typeof(metadata->'tags') = 'array' THEN jsonb_array_length(metadata->'tags') ELSE 0 END = 0
	            AND updated_at < NOW() - INTERVAL '10 minutes'
	          )
	        )
	      ORDER BY CASE WHEN status = 'pending' THEN 0 ELSE 1 END, created_at DESC
	      LIMIT $1`
	rows, err := p.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("list metadata backlog: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// ListPhotosWithAITags returns active photos that have an AI scene description
// so synonym consolidation and empty-tag recovery preserve manual tags.
func (p *PostgresRepository) ListPhotosWithAITags(ctx context.Context) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + `
	      FROM photos
	      WHERE deleted_at IS NULL
	        AND COALESCE(metadata->>'description', '') <> ''
	        AND (
	          CASE WHEN jsonb_typeof(metadata->'tags') = 'array' THEN jsonb_array_length(metadata->'tags') ELSE 0 END > 0
	          OR metadata->'tags' IS NULL
	          OR CASE WHEN jsonb_typeof(metadata->'tags') = 'array' THEN jsonb_array_length(metadata->'tags') ELSE 0 END = 0
	        )`
	rows, err := p.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list ai-tagged photos: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// UpdatePhotoTags atomically replaces metadata.tags on a single photo row.
func (p *PostgresRepository) UpdatePhotoTags(ctx context.Context, photoID uuid.UUID, tags []string) error {
	if tags == nil {
		tags = []string{}
	}
	raw, err := json.Marshal(tags)
	if err != nil {
		return fmt.Errorf("marshal tags: %w", err)
	}
	const q = `UPDATE photos
	           SET metadata = jsonb_set(COALESCE(metadata, '{}'::jsonb), '{tags}', $2::jsonb, true),
	               updated_at = NOW()
	           WHERE id = $1`
	if _, err := p.db.ExecContext(ctx, q, photoID, raw); err != nil {
		return fmt.Errorf("update photo tags %q: %w", photoID, err)
	}
	return nil
}

// ListPhotosNeedingFaceScan returns up to limit active photos that have not
// been face-scanned yet and have no rows in detected_faces.
func (p *PostgresRepository) ListPhotosNeedingFaceScan(ctx context.Context, limit int) ([]*domain.Photo, error) {
	if limit <= 0 {
		limit = 4
	}
	q := `SELECT ` + photoSelectCols + `
	      FROM photos
	      WHERE deleted_at IS NULL
	        AND COALESCE((metadata->>'face_scanned')::boolean, false) = false
	        AND NOT EXISTS (SELECT 1 FROM detected_faces df WHERE df.photo_id = photos.id)
	      ORDER BY created_at DESC
	      LIMIT $1`
	rows, err := p.db.QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("list face-scan backlog: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// MarkPhotoFaceScanned atomically marks metadata.face_scanned=true without
// overwriting concurrent AI tag or EXIF updates.
func (p *PostgresRepository) MarkPhotoFaceScanned(ctx context.Context, photoID uuid.UUID) error {
	const q = `UPDATE photos
	           SET metadata = COALESCE(metadata, '{}'::jsonb) || '{"face_scanned": true}'::jsonb
	           WHERE id = $1`
	if _, err := p.db.ExecContext(ctx, q, photoID); err != nil {
		return fmt.Errorf("mark photo face scanned %q: %w", photoID, err)
	}
	return nil
}

// SearchPhotos filters active user photos by text query, person, album, favorite status, and date range.
func (p *PostgresRepository) SearchPhotos(ctx context.Context, userID uuid.UUID, filter domain.PhotoSearchFilter) ([]*domain.Photo, error) {
	var (
		clauses = []string{"p.user_id = $1", "p.deleted_at IS NULL"}
		args    = []interface{}{userID}
		idx     = 2
	)
	if q := strings.TrimSpace(filter.Query); q != "" {
		clauses = append(clauses, fmt.Sprintf(
			`(p.metadata::text ILIKE $%d OR p.file_path ILIKE $%d OR EXISTS (SELECT 1 FROM albums a WHERE a.id = p.album_id AND a.title ILIKE $%d))`,
			idx, idx, idx,
		))
		args = append(args, "%"+q+"%")
		idx++
	}
	if filter.PersonID != nil && *filter.PersonID != uuid.Nil {
		clauses = append(clauses, fmt.Sprintf(
			`EXISTS (SELECT 1 FROM photo_tags pt WHERE pt.photo_id = p.id AND pt.person_id = $%d)`,
			idx,
		))
		args = append(args, *filter.PersonID)
		idx++
	}
	if filter.AlbumID != nil && *filter.AlbumID != uuid.Nil {
		clauses = append(clauses, fmt.Sprintf(`p.album_id = $%d`, idx))
		args = append(args, *filter.AlbumID)
		idx++
	}
	if filter.Favorites {
		clauses = append(clauses, `p.is_favorite = true`)
	}
	if filter.From != nil {
		clauses = append(clauses, fmt.Sprintf(`p.created_at >= $%d`, idx))
		args = append(args, *filter.From)
		idx++
	}
	if filter.To != nil {
		clauses = append(clauses, fmt.Sprintf(`p.created_at <= $%d`, idx))
		args = append(args, *filter.To)
		idx++
	}

	sqlQuery := `SELECT p.id, p.user_id, p.album_id, p.file_path, COALESCE(p.file_hash, ''), p.metadata, p.status, p.is_favorite, COALESCE(p.spam_status, ''), COALESCE(p.spam_reason, ''), p.deleted_at, p.created_at, p.updated_at
	             FROM photos p WHERE ` + strings.Join(clauses, " AND ") + ` ORDER BY p.created_at DESC`
	rows, err := p.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("search photos: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// UpdatePhotoMetadata persists updated photo metadata, status, and timestamp.
func (p *PostgresRepository) UpdatePhotoMetadata(ctx context.Context, photo *domain.Photo) error {
	const q = `UPDATE photos SET metadata=$1, status=$2, updated_at=$3 WHERE id=$4`
	metadata := photo.Metadata
	if metadata == nil {
		metadata = map[string]interface{}{}
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal photo metadata: %w", err)
	}
	status := photo.Status
	if status == "" {
		status = "pending"
	}
	_, err = p.db.ExecContext(ctx, q, metadataJSON, status, photo.UpdatedAt, photo.ID)
	if err != nil {
		return fmt.Errorf("update photo metadata: %w", err)
	}
	return nil
}

// UpdatePhotoFile replaces the stored image path, hash, metadata, and updated_at timestamp.
func (p *PostgresRepository) UpdatePhotoFile(ctx context.Context, photoID, userID uuid.UUID, filePath, fileHash string, metadata map[string]interface{}, updatedAt time.Time) error {
	const q = `UPDATE photos SET file_path=$1, file_hash=$2, metadata=$3, updated_at=$4 WHERE id=$5 AND user_id=$6 AND deleted_at IS NULL`
	if metadata == nil {
		metadata = map[string]interface{}{}
	}
	metadataJSON, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal photo metadata: %w", err)
	}
	res, err := p.db.ExecContext(ctx, q, filePath, fileHash, metadataJSON, updatedAt, photoID, userID)
	if err != nil {
		return fmt.Errorf("update photo file: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("photo %q not found", photoID)
	}
	return nil
}

// --- Album Share Methods ---

func (p *PostgresRepository) CreateAlbumShare(ctx context.Context, share *domain.AlbumShare) error {
	const q = `INSERT INTO album_shares (id, album_id, user_id, token, expires_at, created_at)
	           VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := p.db.ExecContext(ctx, q, share.ID, share.AlbumID, share.UserID, share.Token, share.ExpiresAt, share.CreatedAt)
	if err != nil {
		return fmt.Errorf("create album share: %w", err)
	}
	return nil
}

func (p *PostgresRepository) GetAlbumShareByToken(ctx context.Context, token string) (*domain.AlbumShare, error) {
	const q = `SELECT id, album_id, user_id, token, expires_at, created_at FROM album_shares WHERE token = $1`
	var (
		share     domain.AlbumShare
		expiresAt sql.NullTime
	)
	err := p.db.QueryRowContext(ctx, q, token).Scan(&share.ID, &share.AlbumID, &share.UserID, &share.Token, &expiresAt, &share.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("get album share: %w", err)
	}
	if expiresAt.Valid {
		t := expiresAt.Time
		share.ExpiresAt = &t
	}
	return &share, nil
}

func (p *PostgresRepository) ListAlbumShares(ctx context.Context, albumID, userID uuid.UUID) ([]*domain.AlbumShare, error) {
	const q = `SELECT id, album_id, user_id, token, expires_at, created_at FROM album_shares WHERE album_id = $1 AND user_id = $2 ORDER BY created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, albumID, userID)
	if err != nil {
		return nil, fmt.Errorf("list album shares: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.AlbumShare, 0)
	for rows.Next() {
		var (
			share     domain.AlbumShare
			expiresAt sql.NullTime
		)
		if err := rows.Scan(&share.ID, &share.AlbumID, &share.UserID, &share.Token, &expiresAt, &share.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan album share: %w", err)
		}
		if expiresAt.Valid {
			t := expiresAt.Time
			share.ExpiresAt = &t
		}
		out = append(out, &share)
	}
	return out, rows.Err()
}

func (p *PostgresRepository) DeleteAlbumShare(ctx context.Context, albumID, userID uuid.UUID) error {
	const q = `DELETE FROM album_shares WHERE album_id = $1 AND user_id = $2`
	_, err := p.db.ExecContext(ctx, q, albumID, userID)
	return err
}

// --- AI Inference Settings ---

func (p *PostgresRepository) GetAISettings(ctx context.Context, userID uuid.UUID) (*domain.AISettings, error) {
	const q = `SELECT user_id, provider, base_url, model, api_key, fallback_providers, timeout_seconds, max_tokens, max_tags_limit, updated_at
	           FROM ai_settings WHERE user_id = $1`
	var s domain.AISettings
	err := p.db.QueryRowContext(ctx, q, userID).Scan(
		&s.UserID, &s.Provider, &s.BaseURL, &s.Model, &s.APIKey,
		pq.Array(&s.FallbackProviders), &s.TimeoutSeconds, &s.MaxTokens, &s.MaxTagsLimit, &s.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if s.FallbackProviders == nil {
		s.FallbackProviders = []string{}
	}
	if s.MaxTagsLimit < 0 {
		s.MaxTagsLimit = 0
	} else if s.MaxTagsLimit > 100 {
		s.MaxTagsLimit = 100
	}
	s.HasAPIKey = s.APIKey != ""
	if s.APIKey != "" {
		s.APIKey = DecryptSettingSecret(s.APIKey)
	}
	return &s, nil
}

func (p *PostgresRepository) UpsertAISettings(ctx context.Context, s *domain.AISettings) error {
	const q = `INSERT INTO ai_settings (user_id, provider, base_url, model, api_key, fallback_providers, timeout_seconds, max_tokens, max_tags_limit, updated_at)
	           VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	           ON CONFLICT (user_id) DO UPDATE SET
	               provider = EXCLUDED.provider,
	               base_url = EXCLUDED.base_url,
	               model = EXCLUDED.model,
	               api_key = EXCLUDED.api_key,
	               fallback_providers = EXCLUDED.fallback_providers,
	               timeout_seconds = EXCLUDED.timeout_seconds,
	               max_tokens = EXCLUDED.max_tokens,
	               max_tags_limit = EXCLUDED.max_tags_limit,
	               updated_at = EXCLUDED.updated_at`
	fallbacks := s.FallbackProviders
	if fallbacks == nil {
		fallbacks = []string{}
	}
	limit := s.MaxTagsLimit
	if limit < 0 {
		limit = 0
	} else if limit > 100 {
		limit = 100
	}
	_, err := p.db.ExecContext(
		ctx, q,
		s.UserID, s.Provider, s.BaseURL, s.Model, EncryptSettingSecret(s.APIKey),
		pq.Array(fallbacks), s.TimeoutSeconds, s.MaxTokens, limit, s.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert ai settings: %w", err)
	}
	s.HasAPIKey = s.APIKey != ""
	return nil
}

// --- Memory Video Reels ---

func scanMemoryVideo(scan func(...interface{}) error) (*domain.MemoryVideo, error) {
	var (
		mv       domain.MemoryVideo
		photoIDs []string
		coverID  sql.NullString
	)
	if err := scan(
		&mv.ID, &mv.UserID, &mv.Title, &mv.Subtitle, &mv.Theme, &mv.SourceType, &mv.SourceID,
		pq.Array(&photoIDs), &coverID, &mv.DurationSeconds, &mv.VideoPath, &mv.Status,
		&mv.ErrorMessage, &mv.CreatedAt, &mv.UpdatedAt,
	); err != nil {
		return nil, err
	}
	mv.PhotoIDs = make([]uuid.UUID, 0, len(photoIDs))
	for _, raw := range photoIDs {
		if id, err := uuid.Parse(raw); err == nil {
			mv.PhotoIDs = append(mv.PhotoIDs, id)
		}
	}
	if coverID.Valid {
		if id, err := uuid.Parse(coverID.String); err == nil {
			mv.CoverPhotoID = &id
		}
	}
	return &mv, nil
}

func (p *PostgresRepository) CreateMemoryVideo(ctx context.Context, mv *domain.MemoryVideo) error {
	const q = `INSERT INTO memory_videos (id, user_id, title, subtitle, theme, source_type, source_id, photo_ids, cover_photo_id, duration_seconds, video_path, status, error_message, created_at, updated_at)
	           VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`
	var cover interface{}
	if mv.CoverPhotoID != nil && *mv.CoverPhotoID != uuid.Nil {
		cover = *mv.CoverPhotoID
	}
	_, err := p.db.ExecContext(
		ctx, q,
		mv.ID, mv.UserID, mv.Title, mv.Subtitle, mv.Theme, mv.SourceType, mv.SourceID,
		pq.Array(mv.PhotoIDs), cover, mv.DurationSeconds, mv.VideoPath, mv.Status,
		mv.ErrorMessage, mv.CreatedAt, mv.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create memory video: %w", err)
	}
	return nil
}

func (p *PostgresRepository) GetMemoryVideoByID(ctx context.Context, id, userID uuid.UUID) (*domain.MemoryVideo, error) {
	const q = `SELECT id, user_id, title, subtitle, theme, source_type, source_id, photo_ids, cover_photo_id, duration_seconds, video_path, status, error_message, created_at, updated_at
	           FROM memory_videos WHERE id = $1 AND user_id = $2`
	mv, err := scanMemoryVideo(p.db.QueryRowContext(ctx, q, id, userID).Scan)
	if err != nil {
		return nil, fmt.Errorf("get memory video %q: %w", id, err)
	}
	return mv, nil
}

func (p *PostgresRepository) ListMemoryVideosByUser(ctx context.Context, userID uuid.UUID) ([]*domain.MemoryVideo, error) {
	const q = `SELECT id, user_id, title, subtitle, theme, source_type, source_id, photo_ids, cover_photo_id, duration_seconds, video_path, status, error_message, created_at, updated_at
	           FROM memory_videos WHERE user_id = $1 ORDER BY created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list memory videos: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.MemoryVideo, 0)
	for rows.Next() {
		mv, err := scanMemoryVideo(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan memory video: %w", err)
		}
		out = append(out, mv)
	}
	return out, rows.Err()
}

func (p *PostgresRepository) UpdateMemoryVideo(ctx context.Context, mv *domain.MemoryVideo) error {
	const q = `UPDATE memory_videos SET duration_seconds = $2, video_path = $3, status = $4, error_message = $5, updated_at = $6
	           WHERE id = $1`
	_, err := p.db.ExecContext(ctx, q, mv.ID, mv.DurationSeconds, mv.VideoPath, mv.Status, mv.ErrorMessage, mv.UpdatedAt)
	if err != nil {
		return fmt.Errorf("update memory video: %w", err)
	}
	return nil
}

func (p *PostgresRepository) DeleteMemoryVideo(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM memory_videos WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete memory video: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("memory video %q not found", id)
	}
	return nil
}

// --- Spam Album & Chunked Upload Sessions ---

// ListSpamPhotos returns active user photos currently classified as spam.
func (p *PostgresRepository) ListSpamPhotos(ctx context.Context, userID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + `
	      FROM photos
	      WHERE user_id = $1 AND deleted_at IS NULL AND spam_status = 'spam'
	      ORDER BY updated_at DESC, created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list spam photos: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}

// UpdatePhotoSpamStatus sets spam_status and spam_reason for one or more active photos owned by userID.
func (p *PostgresRepository) UpdatePhotoSpamStatus(ctx context.Context, userID uuid.UUID, photoIDs []uuid.UUID, status, reason string) (int, error) {
	if len(photoIDs) == 0 {
		return 0, nil
	}
	const q = `UPDATE photos
	           SET spam_status = $1, spam_reason = $2, updated_at = NOW()
	           WHERE user_id = $3 AND id = ANY($4) AND deleted_at IS NULL`
	res, err := p.db.ExecContext(ctx, q, status, reason, userID, pq.Array(photoIDs))
	if err != nil {
		return 0, fmt.Errorf("update spam status: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ScanSpamCandidates returns active user photos along with face_scanned, detected face count,
// and tagged person count so spam classification can run in a single fast pass.
func (p *PostgresRepository) ScanSpamCandidates(ctx context.Context, userID uuid.UUID) ([]domain.SpamScanRow, error) {
	const q = `
		SELECT p.id, p.user_id, p.album_id, p.file_path, COALESCE(p.file_hash, ''),
		       p.metadata, p.status, p.is_favorite, COALESCE(p.spam_status, ''), COALESCE(p.spam_reason, ''),
		       p.deleted_at, p.created_at, p.updated_at,
		       COALESCE((p.metadata->>'face_scanned')::boolean, FALSE),
		       (SELECT COUNT(*) FROM detected_faces df WHERE df.photo_id = p.id),
		       (SELECT COUNT(*) FROM photo_tags pt WHERE pt.photo_id = p.id)
		FROM photos p
		WHERE p.user_id = $1 AND p.deleted_at IS NULL
		ORDER BY p.created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("scan spam candidates: %w", err)
	}
	defer rows.Close()

	var out []domain.SpamScanRow
	for rows.Next() {
		var (
			ph          domain.Photo
			metadata    []byte
			deletedAt   sql.NullTime
			faceScanned bool
			faceCount   int
			tagCount    int
		)
		if err := rows.Scan(
			&ph.ID, &ph.UserID, &ph.AlbumID, &ph.FilePath, &ph.FileHash,
			&metadata, &ph.Status, &ph.IsFavorite, &ph.SpamStatus, &ph.SpamReason,
			&deletedAt, &ph.CreatedAt, &ph.UpdatedAt,
			&faceScanned, &faceCount, &tagCount,
		); err != nil {
			return nil, fmt.Errorf("scan spam row: %w", err)
		}
		if deletedAt.Valid {
			t := deletedAt.Time
			ph.DeletedAt = &t
		}
		if len(metadata) > 0 {
			_ = json.Unmarshal(metadata, &ph.Metadata)
		}
		if ph.Metadata == nil {
			ph.Metadata = map[string]interface{}{}
		}
		out = append(out, domain.SpamScanRow{
			Photo:       &ph,
			FaceScanned: faceScanned,
			FaceCount:   faceCount,
			TagCount:    tagCount,
		})
	}
	return out, rows.Err()
}

// ListUsersWithPhotos returns distinct user IDs that currently have active photos.
func (p *PostgresRepository) ListUsersWithPhotos(ctx context.Context) ([]uuid.UUID, error) {
	const q = `SELECT DISTINCT user_id FROM photos WHERE deleted_at IS NULL`
	rows, err := p.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list users with photos: %w", err)
	}
	defer rows.Close()
	var ids []uuid.UUID
	for rows.Next() {
		var uid uuid.UUID
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		ids = append(ids, uid)
	}
	return ids, rows.Err()
}

func (p *PostgresRepository) CreateUploadSession(ctx context.Context, sess *domain.UploadSession) error {
	const q = `INSERT INTO upload_sessions (id, user_id, album_id, filename, content_type, total_size, uploaded_bytes, expected_sha256, temp_path, status, created_at, updated_at)
	           VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`
	_, err := p.db.ExecContext(ctx, q,
		sess.ID, sess.UserID, sess.AlbumID, sess.Filename, sess.ContentType,
		sess.TotalSize, sess.UploadedBytes, sess.ExpectedSHA256, sess.TempPath,
		sess.Status, sess.CreatedAt, sess.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create upload session: %w", err)
	}
	return nil
}

func (p *PostgresRepository) GetUploadSession(ctx context.Context, id, userID uuid.UUID) (*domain.UploadSession, error) {
	const q = `SELECT id, user_id, album_id, filename, content_type, total_size, uploaded_bytes, expected_sha256, temp_path, status, created_at, updated_at
	           FROM upload_sessions WHERE id = $1 AND user_id = $2`
	var s domain.UploadSession
	if err := p.db.QueryRowContext(ctx, q, id, userID).Scan(
		&s.ID, &s.UserID, &s.AlbumID, &s.Filename, &s.ContentType,
		&s.TotalSize, &s.UploadedBytes, &s.ExpectedSHA256, &s.TempPath,
		&s.Status, &s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return nil, fmt.Errorf("get upload session: %w", err)
	}
	return &s, nil
}

func (p *PostgresRepository) UpdateUploadSessionProgress(ctx context.Context, id, userID uuid.UUID, uploadedBytes int64, status string) error {
	const q = `UPDATE upload_sessions SET uploaded_bytes = $3, status = $4, updated_at = NOW() WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID, uploadedBytes, status)
	if err != nil {
		return fmt.Errorf("update upload session: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("upload session %q not found", id)
	}
	return nil
}

func (p *PostgresRepository) DeleteUploadSession(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM upload_sessions WHERE id = $1 AND user_id = $2`
	_, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete upload session: %w", err)
	}
	return nil
}

// --- Trips ---

func (p *PostgresRepository) CreateTrip(ctx context.Context, trip *domain.Trip) error {
	const q = `INSERT INTO trips (id, user_id, title, description, start_date, end_date, album_id, created_at, updated_at)
	           VALUES ($1, $2, $3, $4, $5::date, $6::date, $7, $8, $9)`
	var alb interface{}
	if trip.AlbumID != nil && *trip.AlbumID != uuid.Nil {
		alb = *trip.AlbumID
	}
	if _, err := p.db.ExecContext(ctx, q,
		trip.ID, trip.UserID, trip.Title, trip.Description,
		trip.StartDate, trip.EndDate, alb, trip.CreatedAt, trip.UpdatedAt,
	); err != nil {
		return fmt.Errorf("create trip: %w", err)
	}
	return nil
}

func (p *PostgresRepository) ListTrips(ctx context.Context, userID uuid.UUID) ([]*domain.Trip, error) {
	const q = `
		SELECT t.id, t.user_id, t.title, COALESCE(t.description, ''),
		       TO_CHAR(t.start_date, 'YYYY-MM-DD'), TO_CHAR(t.end_date, 'YYYY-MM-DD'),
		       t.album_id,
		       COALESCE((SELECT COUNT(*) FROM photos p WHERE p.album_id = t.album_id AND p.deleted_at IS NULL), 0),
		       (SELECT p.id FROM photos p WHERE p.album_id = t.album_id AND p.deleted_at IS NULL ORDER BY p.is_favorite DESC, p.created_at DESC LIMIT 1),
		       t.created_at, t.updated_at
		FROM trips t
		WHERE t.user_id = $1
		ORDER BY t.start_date DESC, t.created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list trips: %w", err)
	}
	defer rows.Close()
	out := make([]*domain.Trip, 0)
	for rows.Next() {
		var tr domain.Trip
		if err := rows.Scan(
			&tr.ID, &tr.UserID, &tr.Title, &tr.Description,
			&tr.StartDate, &tr.EndDate, &tr.AlbumID,
			&tr.PhotoCount, &tr.CoverPhotoID, &tr.CreatedAt, &tr.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan trip: %w", err)
		}
		out = append(out, &tr)
	}
	return out, rows.Err()
}

func (p *PostgresRepository) GetTrip(ctx context.Context, id, userID uuid.UUID) (*domain.Trip, error) {
	const q = `
		SELECT t.id, t.user_id, t.title, COALESCE(t.description, ''),
		       TO_CHAR(t.start_date, 'YYYY-MM-DD'), TO_CHAR(t.end_date, 'YYYY-MM-DD'),
		       t.album_id,
		       COALESCE((SELECT COUNT(*) FROM photos p WHERE p.album_id = t.album_id AND p.deleted_at IS NULL), 0),
		       (SELECT p.id FROM photos p WHERE p.album_id = t.album_id AND p.deleted_at IS NULL ORDER BY p.is_favorite DESC, p.created_at DESC LIMIT 1),
		       t.created_at, t.updated_at
		FROM trips t
		WHERE t.id = $1 AND t.user_id = $2`
	var tr domain.Trip
	if err := p.db.QueryRowContext(ctx, q, id, userID).Scan(
		&tr.ID, &tr.UserID, &tr.Title, &tr.Description,
		&tr.StartDate, &tr.EndDate, &tr.AlbumID,
		&tr.PhotoCount, &tr.CoverPhotoID, &tr.CreatedAt, &tr.UpdatedAt,
	); err != nil {
		return nil, fmt.Errorf("get trip %q: %w", id, err)
	}
	return &tr, nil
}

func (p *PostgresRepository) UpdateTripAlbum(ctx context.Context, id, userID uuid.UUID, albumID *uuid.UUID) error {
	var alb interface{}
	if albumID != nil && *albumID != uuid.Nil {
		alb = *albumID
	}
	const q = `UPDATE trips SET album_id = $3, updated_at = NOW() WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID, alb)
	if err != nil {
		return fmt.Errorf("update trip album: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("trip %q not found", id)
	}
	return nil
}

func (p *PostgresRepository) DeleteTrip(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM trips WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete trip: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("trip %q not found", id)
	}
	return nil
}
