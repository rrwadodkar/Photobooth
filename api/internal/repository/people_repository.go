package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
)

// toFloat converts a scanned nullable value (interface{}) into a *float64.
// nil stays nil; a float64 is returned by value.
func toFloat(v interface{}) *float64 {
	if v == nil {
		return nil
	}
	switch n := v.(type) {
	case float64:
		return &n
	case nil:
		return nil
	default:
		return nil
	}
}

// --- People ---

func (p *PostgresRepository) CreatePerson(ctx context.Context, person *domain.Person) error {
	const q = `INSERT INTO people (id, user_id, name, created_at) VALUES ($1, $2, $3, $4)`
	_, err := p.db.ExecContext(ctx, q, person.ID, person.UserID, person.Name, person.CreatedAt)
	if err != nil {
		return fmt.Errorf("create person %q: %w", person.Name, err)
	}
	return nil
}

func (p *PostgresRepository) ListPeople(ctx context.Context, userID uuid.UUID) ([]*domain.Person, error) {
	const q = `SELECT id, user_id, name, created_at FROM people WHERE user_id = $1 ORDER BY name ASC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list people for user %q: %w", userID, err)
	}
	defer rows.Close()

	var people = make([]*domain.Person, 0)
	for rows.Next() {
		var person domain.Person
		if err := rows.Scan(&person.ID, &person.UserID, &person.Name, &person.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan person: %w", err)
		}
		people = append(people, &person)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list people rows: %w", err)
	}
	return people, nil
}

func (p *PostgresRepository) GetPerson(ctx context.Context, id, userID uuid.UUID) (*domain.Person, error) {
	const q = `SELECT id, user_id, name, created_at FROM people WHERE id = $1 AND user_id = $2`
	var person domain.Person
	err := p.db.QueryRowContext(ctx, q, id, userID).Scan(&person.ID, &person.UserID, &person.Name, &person.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("person %q not found", id)
		}
		return nil, fmt.Errorf("get person %q: %w", id, err)
	}
	return &person, nil
}

func (p *PostgresRepository) UpdatePerson(ctx context.Context, id, userID uuid.UUID, name string) (*domain.Person, error) {
	const q = `UPDATE people SET name = $3 WHERE id = $1 AND user_id = $2 RETURNING id, user_id, name, created_at`
	var person domain.Person
	err := p.db.QueryRowContext(ctx, q, id, userID, name).Scan(&person.ID, &person.UserID, &person.Name, &person.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("person %q not found", id)
		}
		return nil, fmt.Errorf("update person %q: %w", id, err)
	}
	return &person, nil
}

func (p *PostgresRepository) DeletePerson(ctx context.Context, id, userID uuid.UUID) error {
	// photo_tags cascade-delete via ON DELETE CASCADE on person_id.
	const q = `DELETE FROM people WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete person %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("person %q not found", id)
	}
	return nil
}

// MergePeople reassigns all tags, face references, and detected face matches from sourceID to targetID, then deletes sourceID.
func (p *PostgresRepository) MergePeople(ctx context.Context, userID, sourceID, targetID uuid.UUID) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin merge people: %w", err)
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM people WHERE user_id = $1 AND id IN ($2, $3)`, userID, sourceID, targetID).Scan(&count); err != nil {
		return fmt.Errorf("verify people: %w", err)
	}
	if count != 2 {
		return fmt.Errorf("source or target person not found")
	}

	if _, err := tx.ExecContext(ctx, `UPDATE photo_tags SET person_id = $1 WHERE person_id = $2 AND user_id = $3`, targetID, sourceID, userID); err != nil {
		return fmt.Errorf("reassign photo tags: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE person_faces SET person_id = $1 WHERE person_id = $2 AND user_id = $3`, targetID, sourceID, userID); err != nil {
		return fmt.Errorf("reassign person faces: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE detected_faces SET person_id = $1 WHERE person_id = $2 AND user_id = $3`, targetID, sourceID, userID); err != nil {
		return fmt.Errorf("reassign detected faces: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM people WHERE id = $1 AND user_id = $2`, sourceID, userID); err != nil {
		return fmt.Errorf("delete merged person: %w", err)
	}
	return tx.Commit()
}

// --- Photo tags ---

func (p *PostgresRepository) CreatePhotoTag(ctx context.Context, tag *domain.PhotoTag) error {
	const q = `INSERT INTO photo_tags (id, photo_id, person_id, user_id, x, y, w, h, created_at)
	             VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	var x, y, w, h interface{}
	if tag.X != nil {
		x = *tag.X
	}
	if tag.Y != nil {
		y = *tag.Y
	}
	if tag.W != nil {
		w = *tag.W
	}
	if tag.H != nil {
		h = *tag.H
	}
	_, err := p.db.ExecContext(ctx, q, tag.ID, tag.PhotoID, tag.PersonID, tag.UserID, x, y, w, h, tag.CreatedAt)
	if err != nil {
		return fmt.Errorf("create photo tag: %w", err)
	}
	return nil
}

func (p *PostgresRepository) ListTagsByPhoto(ctx context.Context, photoID uuid.UUID) ([]*domain.PhotoTag, error) {
	const q = `SELECT t.id, t.photo_id, t.person_id, t.user_id, t.x, t.y, t.w, t.h, t.created_at,
	                 pe.id, pe.user_id, pe.name, pe.created_at
	          FROM photo_tags t
	          JOIN people pe ON pe.id = t.person_id
	          WHERE t.photo_id = $1
	          ORDER BY t.created_at ASC`
	rows, err := p.db.QueryContext(ctx, q, photoID)
	if err != nil {
		return nil, fmt.Errorf("list tags for photo %q: %w", photoID, err)
	}
	defer rows.Close()

	tags := make([]*domain.PhotoTag, 0)
	for rows.Next() {
		var tag domain.PhotoTag
		var person domain.Person
		// Scan nullable box coords into sql.NullFloat64-style via pointers is
		// handled by scanning into *float64 when non-null; use sql.RawBytes-free approach:
		// scan into pointers directly works for NULL in lib/pq when target is **? We
		// instead scan into interface{} slots.
		_ = person
		var x, y, w, h interface{}
		if err := rows.Scan(&tag.ID, &tag.PhotoID, &tag.PersonID, &tag.UserID,
			&x, &y, &w, &h, &tag.CreatedAt,
			&person.ID, &person.UserID, &person.Name, &person.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		tag.Person = &person
		tag.X = toFloat(x)
		tag.Y = toFloat(y)
		tag.W = toFloat(w)
		tag.H = toFloat(h)
		tag.PhotoURL = "/api/v1/photos/" + tag.PhotoID.String()
		tags = append(tags, &tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tag rows: %w", err)
	}
	return tags, nil
}

func (p *PostgresRepository) DeletePhotoTag(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM photo_tags WHERE id = $1 AND user_id = $2 RETURNING photo_id, person_id`
	var photoID, personID uuid.UUID
	err := p.db.QueryRowContext(ctx, q, id, userID).Scan(&photoID, &personID)
	if err == sql.ErrNoRows {
		return fmt.Errorf("photo tag %q not found", id)
	}
	if err != nil {
		return fmt.Errorf("delete photo tag %q: %w", id, err)
	}
	_, _ = p.db.ExecContext(
		ctx,
		`UPDATE detected_faces SET person_id = NULL WHERE photo_id = $1 AND person_id = $2 AND user_id = $3`,
		photoID, personID, userID,
	)
	return nil
}

// ListPhotosByPerson returns every active photo the given person is tagged in, across
// all of the user's albums (the "identified in all albums" view).
func (p *PostgresRepository) ListPhotosByPerson(ctx context.Context, personID, userID uuid.UUID) ([]*domain.Photo, error) {
	const q = `SELECT DISTINCT ph.id, ph.user_id, ph.album_id, ph.file_path, COALESCE(ph.file_hash, ''), ph.metadata, ph.status, ph.is_favorite, COALESCE(ph.spam_status, ''), COALESCE(ph.spam_reason, ''), ph.deleted_at, ph.created_at, ph.updated_at
	           FROM photo_tags t
	           JOIN photos ph ON ph.id = t.photo_id
	           WHERE t.person_id = $1 AND t.user_id = $2 AND ph.deleted_at IS NULL
	           ORDER BY ph.created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, personID, userID)
	if err != nil {
		return nil, fmt.Errorf("list photos by person %q: %w", personID, err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}
