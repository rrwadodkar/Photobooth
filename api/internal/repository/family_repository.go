package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
)

func (p *PostgresRepository) CreateFamily(ctx context.Context, family *domain.Family) error {
	const q = `INSERT INTO families (id, user_id, name, description, created_at, updated_at)
	           VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := p.db.ExecContext(ctx, q, family.ID, family.UserID, family.Name, family.Description, family.CreatedAt, family.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create family %q: %w", family.Name, err)
	}
	return nil
}

func (p *PostgresRepository) ListFamilies(ctx context.Context, userID uuid.UUID) ([]*domain.Family, error) {
	const q = `SELECT id, user_id, name, description, created_at, updated_at
	           FROM families
	           WHERE user_id = $1
	           ORDER BY name ASC, created_at ASC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list families: %w", err)
	}
	defer rows.Close()

	families := make([]*domain.Family, 0)
	byID := make(map[uuid.UUID]*domain.Family)
	for rows.Next() {
		var f domain.Family
		if err := rows.Scan(&f.ID, &f.UserID, &f.Name, &f.Description, &f.CreatedAt, &f.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan family: %w", err)
		}
		f.MemberIDs = []uuid.UUID{}
		f.Members = []*domain.Person{}
		byID[f.ID] = &f
		families = append(families, &f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate families: %w", err)
	}
	if len(families) == 0 {
		return families, nil
	}

	const mq = `SELECT fm.family_id, pe.id, pe.user_id, pe.name, pe.created_at
	            FROM family_members fm
	            JOIN families f ON f.id = fm.family_id
	            JOIN people pe ON pe.id = fm.person_id
	            WHERE f.user_id = $1
	            ORDER BY pe.name ASC`
	mrows, err := p.db.QueryContext(ctx, mq, userID)
	if err != nil {
		return nil, fmt.Errorf("list family members: %w", err)
	}
	defer mrows.Close()

	for mrows.Next() {
		var (
			fid uuid.UUID
			per domain.Person
		)
		if err := mrows.Scan(&fid, &per.ID, &per.UserID, &per.Name, &per.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan family member: %w", err)
		}
		if fam, ok := byID[fid]; ok {
			fam.MemberIDs = append(fam.MemberIDs, per.ID)
			fam.Members = append(fam.Members, &per)
		}
	}
	return families, mrows.Err()
}

func (p *PostgresRepository) GetFamily(ctx context.Context, id, userID uuid.UUID) (*domain.Family, error) {
	const q = `SELECT id, user_id, name, description, created_at, updated_at
	           FROM families WHERE id = $1 AND user_id = $2`
	var f domain.Family
	err := p.db.QueryRowContext(ctx, q, id, userID).Scan(&f.ID, &f.UserID, &f.Name, &f.Description, &f.CreatedAt, &f.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("family %q not found", id)
		}
		return nil, fmt.Errorf("get family %q: %w", id, err)
	}
	f.MemberIDs = []uuid.UUID{}
	f.Members = []*domain.Person{}

	const mq = `SELECT pe.id, pe.user_id, pe.name, pe.created_at
	            FROM family_members fm
	            JOIN people pe ON pe.id = fm.person_id
	            WHERE fm.family_id = $1 AND pe.user_id = $2
	            ORDER BY pe.name ASC`
	mrows, err := p.db.QueryContext(ctx, mq, id, userID)
	if err != nil {
		return nil, fmt.Errorf("get family members: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var per domain.Person
		if err := mrows.Scan(&per.ID, &per.UserID, &per.Name, &per.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan family member: %w", err)
		}
		f.MemberIDs = append(f.MemberIDs, per.ID)
		f.Members = append(f.Members, &per)
	}
	return &f, mrows.Err()
}

func (p *PostgresRepository) DeleteFamily(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM families WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete family %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("family %q not found", id)
	}
	return nil
}

func (p *PostgresRepository) AddPersonToFamily(ctx context.Context, userID, familyID, personID uuid.UUID) error {
	var fCount, pCount int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM families WHERE id = $1 AND user_id = $2`, familyID, userID).Scan(&fCount); err != nil || fCount == 0 {
		return fmt.Errorf("family not found")
	}
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM people WHERE id = $1 AND user_id = $2`, personID, userID).Scan(&pCount); err != nil || pCount == 0 {
		return fmt.Errorf("person not found")
	}
	const q = `INSERT INTO family_members (family_id, person_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`
	if _, err := p.db.ExecContext(ctx, q, familyID, personID); err != nil {
		return fmt.Errorf("add person to family: %w", err)
	}
	return nil
}

func (p *PostgresRepository) RemovePersonFromFamily(ctx context.Context, userID, familyID, personID uuid.UUID) error {
	var fCount int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM families WHERE id = $1 AND user_id = $2`, familyID, userID).Scan(&fCount); err != nil || fCount == 0 {
		return fmt.Errorf("family not found")
	}
	const q = `DELETE FROM family_members WHERE family_id = $1 AND person_id = $2`
	if _, err := p.db.ExecContext(ctx, q, familyID, personID); err != nil {
		return fmt.Errorf("remove person from family: %w", err)
	}
	return nil
}

// ListPhotosByFamily returns all non-trashed user photos where at least one
// member of familyID is tagged.
func (p *PostgresRepository) ListPhotosByFamily(ctx context.Context, userID, familyID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + `
	      FROM photos
	      WHERE user_id = $1
	        AND deleted_at IS NULL
	        AND id IN (
	            SELECT pt.photo_id
	            FROM photo_tags pt
	            JOIN family_members fm ON fm.person_id = pt.person_id
	            JOIN families f ON f.id = fm.family_id
	            WHERE f.id = $2 AND f.user_id = $1
	        )
	      ORDER BY created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID, familyID)
	if err != nil {
		return nil, fmt.Errorf("list photos by family: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}
