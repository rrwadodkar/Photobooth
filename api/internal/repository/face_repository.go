package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"photobooth-api/internal/domain"
)

// --- Person face references (enrolled embeddings) ---

// ListPersonFaces returns every enrolled reference face for a user.
func (p *PostgresRepository) ListPersonFaces(ctx context.Context, userID uuid.UUID) ([]*domain.PersonFace, error) {
	const q = `SELECT id, user_id, person_id, embedding, created_at FROM person_faces WHERE user_id = $1`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list person faces: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.PersonFace, 0)
	for rows.Next() {
		var pf domain.PersonFace
		if err := rows.Scan(&pf.ID, &pf.UserID, &pf.PersonID, pq.Array(&pf.Embedding), &pf.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan person face: %w", err)
		}
		out = append(out, &pf)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate person faces: %w", err)
	}
	return out, nil
}

// AddPersonFace inserts one enrolled reference face.
func (p *PostgresRepository) AddPersonFace(ctx context.Context, pf *domain.PersonFace) error {
	const q = `INSERT INTO person_faces (id, user_id, person_id, embedding, created_at)
	             VALUES ($1, $2, $3, $4, $5)`
	if _, err := p.db.ExecContext(ctx, q, pf.ID, pf.UserID, pf.PersonID, pq.Array(pf.Embedding), pf.CreatedAt); err != nil {
		return fmt.Errorf("add person face: %w", err)
	}
	return nil
}

// --- Detected faces (per-photo) ---

const detectedSelect = `SELECT df.id, df.photo_id, df.user_id, df.x, df.y, df.w, df.h, df.embedding,
	                       df.person_id, df.score, df.created_at,
	                       pe.id, pe.user_id, pe.name, pe.created_at
	                FROM detected_faces df
	                LEFT JOIN people pe ON pe.id = df.person_id
	                WHERE df.photo_id = $1
	                ORDER BY df.y, df.x`

// scanDetectedFace scans one row (with optional LEFT JOIN people) into a
// DetectedFace. Nullable columns are scanned into sql.Null* to stay
// driver-agnostic; embeddings are float8[] scanned natively into []float64.
func scanDetectedFace(scan func(...interface{}) error) (*domain.DetectedFace, error) {
	var (
		df       domain.DetectedFace
		personID sql.NullString
		score    sql.NullFloat64
		pID      sql.NullString
		pUserID  sql.NullString
		pName    sql.NullString
		_        sql.NullTime
	)
	if err := scan(
		&df.ID, &df.PhotoID, &df.UserID, &df.X, &df.Y, &df.W, &df.H, pq.Array(&df.Embedding),
		&personID, &score, &df.CreatedAt,
		&pID, &pUserID, &pName, new(sql.NullTime),
	); err != nil {
		return nil, err
	}
	if personID.Valid {
		if parsed, err := uuid.Parse(personID.String); err == nil {
			df.PersonID = &parsed
		}
	}
	if score.Valid {
		s := score.Float64
		df.Score = &s
	}
	if pID.Valid {
		if parsed, err := uuid.Parse(pID.String); err == nil {
			df.Person = &domain.Person{ID: parsed}
			if pUserID.Valid {
				if up, err := uuid.Parse(pUserID.String); err == nil {
					df.Person.UserID = up
				}
			}
			df.Person.Name = pName.String
		}
	}
	return &df, nil
}

// ListDetectedFaces returns all detections for a photo, with the matched person joined.
func (p *PostgresRepository) ListDetectedFaces(ctx context.Context, photoID uuid.UUID) ([]*domain.DetectedFace, error) {
	rows, err := p.db.QueryContext(ctx, detectedSelect, photoID)
	if err != nil {
		return nil, fmt.Errorf("list detected faces: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.DetectedFace, 0)
	for rows.Next() {
		df, err := scanDetectedFace(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan detected face: %w", err)
		}
		out = append(out, df)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate detected faces: %w", err)
	}
	return out, nil
}

const detectedSelectByID = `SELECT df.id, df.photo_id, df.user_id, df.x, df.y, df.w, df.h, df.embedding,
	                        df.person_id, df.score, df.created_at,
	                        pe.id, pe.user_id, pe.name, pe.created_at
	                 FROM detected_faces df
	                 LEFT JOIN people pe ON pe.id = df.person_id
	                 WHERE df.id = $1 AND df.user_id = $2`

// ListUnidentifiedDetectedFaces returns all unidentified detections across the user's active photos.
func (p *PostgresRepository) ListUnidentifiedDetectedFaces(ctx context.Context, userID uuid.UUID) ([]*domain.DetectedFace, error) {
	const q = `SELECT df.id, df.photo_id, df.user_id, df.x, df.y, df.w, df.h, df.embedding,
	                  df.person_id, df.score, df.created_at,
	                  NULL::uuid, NULL::uuid, NULL::text, NULL::timestamptz
	           FROM detected_faces df
	           JOIN photos ph ON ph.id = df.photo_id
	           WHERE df.user_id = $1 AND df.person_id IS NULL AND ph.deleted_at IS NULL
	           ORDER BY df.created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list unidentified detected faces: %w", err)
	}
	defer rows.Close()

	out := make([]*domain.DetectedFace, 0)
	for rows.Next() {
		df, err := scanDetectedFace(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan unidentified detected face: %w", err)
		}
		out = append(out, df)
	}
	return out, rows.Err()
}

// GetDetectedFace returns a single detection (with person joined) for the given user.
func (p *PostgresRepository) GetDetectedFace(ctx context.Context, id, userID uuid.UUID) (*domain.DetectedFace, error) {
	row := p.db.QueryRowContext(ctx, detectedSelectByID, id, userID)
	return scanDetectedFace(row.Scan)
}

// ReplaceDetectedFaces clears a photo's detections and inserts the new set in a
// single transaction so a crashed run never leaves a half-written result.
func (p *PostgresRepository) ReplaceDetectedFaces(ctx context.Context, photoID uuid.UUID, faces []domain.DetectedFace) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace detected faces: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM detected_faces WHERE photo_id = $1`, photoID); err != nil {
		return fmt.Errorf("clear detected faces: %w", err)
	}
	for i := range faces {
		f := &faces[i]
		var pid interface{}
		if f.PersonID != nil {
			pid = *f.PersonID
		}
		var score interface{}
		if f.Score != nil {
			score = *f.Score
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO detected_faces (id, photo_id, user_id, x, y, w, h, embedding, person_id, score, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			f.ID, photoID, f.UserID, f.X, f.Y, f.W, f.H, pq.Array(f.Embedding), pid, score, f.CreatedAt,
		); err != nil {
			return fmt.Errorf("insert detected face: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace detected faces: %w", err)
	}
	return nil
}

// SetDetectedFaceMatch records the auto-match for a detected face.
func (p *PostgresRepository) SetDetectedFaceMatch(ctx context.Context, id uuid.UUID, personID uuid.UUID) error {
	_, err := p.db.ExecContext(ctx,
		`UPDATE detected_faces SET person_id = $2 WHERE id = $1`,
		id, personID,
	)
	if err != nil {
		return fmt.Errorf("set detected face match: %w", err)
	}
	return nil
}

// GetPersonAvatarSource finds a photo path and normalized face bounding box for a person.
func (p *PostgresRepository) GetPersonAvatarSource(ctx context.Context, personID, userID uuid.UUID) (string, [4]float64, error) {
	var (
		filePath string
		box      [4]float64
	)
	const qDetected = `SELECT ph.file_path, df.x, df.y, df.w, df.h
	                   FROM detected_faces df
	                   JOIN photos ph ON ph.id = df.photo_id
	                   WHERE df.person_id = $1 AND df.user_id = $2 AND ph.deleted_at IS NULL
	                   ORDER BY df.w * df.h DESC, df.created_at DESC
	                   LIMIT 1`
	if err := p.db.QueryRowContext(ctx, qDetected, personID, userID).Scan(&filePath, &box[0], &box[1], &box[2], &box[3]); err == nil {
		return filePath, box, nil
	}

	const qTagged = `SELECT ph.file_path, pt.x, pt.y, pt.w, pt.h
	                 FROM photo_tags pt
	                 JOIN photos ph ON ph.id = pt.photo_id
	                 WHERE pt.person_id = $1 AND pt.user_id = $2 AND ph.deleted_at IS NULL
	                   AND pt.x IS NOT NULL AND pt.y IS NOT NULL AND pt.w IS NOT NULL AND pt.h IS NOT NULL
	                 ORDER BY pt.created_at DESC
	                 LIMIT 1`
	if err := p.db.QueryRowContext(ctx, qTagged, personID, userID).Scan(&filePath, &box[0], &box[1], &box[2], &box[3]); err != nil {
		return "", box, fmt.Errorf("no boxed face found for person %s", personID)
	}
	return filePath, box, nil
}

// ListUsersWithFaceMatchBacklog returns user IDs that have both enrolled
// reference faces and unidentified detected faces waiting to be matched.
func (p *PostgresRepository) ListUsersWithFaceMatchBacklog(ctx context.Context) ([]uuid.UUID, error) {
	const q = `SELECT DISTINCT pf.user_id
	           FROM person_faces pf
	           WHERE EXISTS (
	               SELECT 1
	               FROM detected_faces df
	               JOIN photos ph ON ph.id = df.photo_id
	               WHERE df.user_id = pf.user_id
	                 AND df.person_id IS NULL
	                 AND ph.deleted_at IS NULL
	           )`
	rows, err := p.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("list face-match backlog users: %w", err)
	}
	defer rows.Close()

	var out []uuid.UUID
	for rows.Next() {
		var uid uuid.UUID
		if err := rows.Scan(&uid); err != nil {
			return nil, fmt.Errorf("scan user id: %w", err)
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}
