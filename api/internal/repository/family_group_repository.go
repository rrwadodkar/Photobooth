package repository

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
)

func (p *PostgresRepository) CreateFamilyGroup(ctx context.Context, group *domain.FamilyGroup) error {
	const q = `INSERT INTO family_groups (id, user_id, name, description, created_at, updated_at)
	           VALUES ($1, $2, $3, $4, $5, $6)`
	_, err := p.db.ExecContext(ctx, q, group.ID, group.UserID, group.Name, group.Description, group.CreatedAt, group.UpdatedAt)
	if err != nil {
		return fmt.Errorf("create family group %q: %w", group.Name, err)
	}
	return nil
}

func (p *PostgresRepository) ListFamilyGroups(ctx context.Context, userID uuid.UUID) ([]*domain.FamilyGroup, error) {
	const q = `SELECT id, user_id, name, description, created_at, updated_at
	           FROM family_groups
	           WHERE user_id = $1
	           ORDER BY name ASC, created_at ASC`
	rows, err := p.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("list family groups: %w", err)
	}
	defer rows.Close()

	groups := make([]*domain.FamilyGroup, 0)
	byID := make(map[uuid.UUID]*domain.FamilyGroup)
	for rows.Next() {
		var g domain.FamilyGroup
		if err := rows.Scan(&g.ID, &g.UserID, &g.Name, &g.Description, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan family group: %w", err)
		}
		g.FamilyIDs = []uuid.UUID{}
		g.Families = []*domain.Family{}
		byID[g.ID] = &g
		groups = append(groups, &g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate family groups: %w", err)
	}
	if len(groups) == 0 {
		return groups, nil
	}

	families, err := p.ListFamilies(ctx, userID)
	if err != nil {
		return nil, err
	}
	famByID := make(map[uuid.UUID]*domain.Family, len(families))
	for _, f := range families {
		famByID[f.ID] = f
	}

	const mq = `SELECT fgm.group_id, fgm.family_id
	            FROM family_group_members fgm
	            JOIN family_groups fg ON fg.id = fgm.group_id
	            JOIN families f ON f.id = fgm.family_id
	            WHERE fg.user_id = $1 AND f.user_id = $1
	            ORDER BY f.name ASC`
	mrows, err := p.db.QueryContext(ctx, mq, userID)
	if err != nil {
		return nil, fmt.Errorf("list family group members: %w", err)
	}
	defer mrows.Close()

	for mrows.Next() {
		var gid, fid uuid.UUID
		if err := mrows.Scan(&gid, &fid); err != nil {
			return nil, fmt.Errorf("scan family group member: %w", err)
		}
		grp, okG := byID[gid]
		fam, okF := famByID[fid]
		if okG && okF {
			grp.FamilyIDs = append(grp.FamilyIDs, fid)
			grp.Families = append(grp.Families, fam)
		}
	}
	return groups, mrows.Err()
}

func (p *PostgresRepository) GetFamilyGroup(ctx context.Context, id, userID uuid.UUID) (*domain.FamilyGroup, error) {
	const q = `SELECT id, user_id, name, description, created_at, updated_at
	           FROM family_groups WHERE id = $1 AND user_id = $2`
	var g domain.FamilyGroup
	err := p.db.QueryRowContext(ctx, q, id, userID).Scan(&g.ID, &g.UserID, &g.Name, &g.Description, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("family group %q not found", id)
		}
		return nil, fmt.Errorf("get family group %q: %w", id, err)
	}
	g.FamilyIDs = []uuid.UUID{}
	g.Families = []*domain.Family{}

	families, err := p.ListFamilies(ctx, userID)
	if err != nil {
		return nil, err
	}
	famByID := make(map[uuid.UUID]*domain.Family, len(families))
	for _, f := range families {
		famByID[f.ID] = f
	}

	const mq = `SELECT fgm.family_id
	            FROM family_group_members fgm
	            JOIN families f ON f.id = fgm.family_id
	            WHERE fgm.group_id = $1 AND f.user_id = $2
	            ORDER BY f.name ASC`
	mrows, err := p.db.QueryContext(ctx, mq, id, userID)
	if err != nil {
		return nil, fmt.Errorf("get family group members: %w", err)
	}
	defer mrows.Close()
	for mrows.Next() {
		var fid uuid.UUID
		if err := mrows.Scan(&fid); err != nil {
			return nil, fmt.Errorf("scan family group member: %w", err)
		}
		if fam, ok := famByID[fid]; ok {
			g.FamilyIDs = append(g.FamilyIDs, fid)
			g.Families = append(g.Families, fam)
		}
	}
	return &g, mrows.Err()
}

func (p *PostgresRepository) DeleteFamilyGroup(ctx context.Context, id, userID uuid.UUID) error {
	const q = `DELETE FROM family_groups WHERE id = $1 AND user_id = $2`
	res, err := p.db.ExecContext(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("delete family group %q: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("family group %q not found", id)
	}
	return nil
}

func (p *PostgresRepository) AddFamilyToGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) error {
	var gCount, fCount int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM family_groups WHERE id = $1 AND user_id = $2`, groupID, userID).Scan(&gCount); err != nil || gCount == 0 {
		return fmt.Errorf("family group not found")
	}
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM families WHERE id = $1 AND user_id = $2`, familyID, userID).Scan(&fCount); err != nil || fCount == 0 {
		return fmt.Errorf("family not found")
	}
	const q = `INSERT INTO family_group_members (group_id, family_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`
	if _, err := p.db.ExecContext(ctx, q, groupID, familyID); err != nil {
		return fmt.Errorf("add family to group: %w", err)
	}
	return nil
}

func (p *PostgresRepository) RemoveFamilyFromGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) error {
	var gCount int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM family_groups WHERE id = $1 AND user_id = $2`, groupID, userID).Scan(&gCount); err != nil || gCount == 0 {
		return fmt.Errorf("family group not found")
	}
	const q = `DELETE FROM family_group_members WHERE group_id = $1 AND family_id = $2`
	if _, err := p.db.ExecContext(ctx, q, groupID, familyID); err != nil {
		return fmt.Errorf("remove family from group: %w", err)
	}
	return nil
}

// ListPhotosByFamilyGroup returns all non-trashed user photos where at least one
// member of any family in groupID is tagged.
func (p *PostgresRepository) ListPhotosByFamilyGroup(ctx context.Context, userID, groupID uuid.UUID) ([]*domain.Photo, error) {
	q := `SELECT ` + photoSelectCols + `
	      FROM photos
	      WHERE user_id = $1
	        AND deleted_at IS NULL
	        AND id IN (
	            SELECT pt.photo_id
	            FROM photo_tags pt
	            JOIN family_members fm ON fm.person_id = pt.person_id
	            JOIN family_group_members fgm ON fgm.family_id = fm.family_id
	            JOIN families f ON f.id = fgm.family_id
	            JOIN family_groups fg ON fg.id = fgm.group_id
	            WHERE fg.id = $2 AND fg.user_id = $1 AND f.user_id = $1
	        )
	      ORDER BY created_at DESC`
	rows, err := p.db.QueryContext(ctx, q, userID, groupID)
	if err != nil {
		return nil, fmt.Errorf("list photos by family group: %w", err)
	}
	defer rows.Close()
	return scanPhotoRows(rows)
}
