package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

// FamilyService manages user-defined families and membership.
type FamilyService struct {
	repo repository.Repository
}

func NewFamilyService(repo repository.Repository) *FamilyService {
	return &FamilyService{repo: repo}
}

func (s *FamilyService) CreateFamily(ctx context.Context, userID uuid.UUID, name, description string, memberIDs []uuid.UUID) (*domain.Family, error) {
	cleanName := trimSpace(name)
	if cleanName == "" {
		return nil, errors.New("family name cannot be empty")
	}
	if len(cleanName) > 100 {
		cleanName = cleanName[:100]
	}
	now := time.Now()
	fam := &domain.Family{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        cleanName,
		Description: trimSpace(description),
		MemberIDs:   []uuid.UUID{},
		Members:     []*domain.Person{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateFamily(ctx, fam); err != nil {
		return nil, err
	}
	for _, pid := range memberIDs {
		if pid != uuid.Nil {
			_ = s.repo.AddPersonToFamily(ctx, userID, fam.ID, pid)
		}
	}
	if full, err := s.repo.GetFamily(ctx, fam.ID, userID); err == nil && full != nil {
		return full, nil
	}
	return fam, nil
}

func (s *FamilyService) ListFamilies(ctx context.Context, userID uuid.UUID) ([]*domain.Family, error) {
	return s.repo.ListFamilies(ctx, userID)
}

func (s *FamilyService) GetFamily(ctx context.Context, userID, familyID uuid.UUID) (*domain.Family, error) {
	return s.repo.GetFamily(ctx, familyID, userID)
}

func (s *FamilyService) DeleteFamily(ctx context.Context, userID, familyID uuid.UUID) error {
	return s.repo.DeleteFamily(ctx, familyID, userID)
}

func (s *FamilyService) AddMember(ctx context.Context, userID, familyID, personID uuid.UUID) (*domain.Family, error) {
	if err := s.repo.AddPersonToFamily(ctx, userID, familyID, personID); err != nil {
		return nil, err
	}
	return s.repo.GetFamily(ctx, familyID, userID)
}

func (s *FamilyService) RemoveMember(ctx context.Context, userID, familyID, personID uuid.UUID) (*domain.Family, error) {
	if err := s.repo.RemovePersonFromFamily(ctx, userID, familyID, personID); err != nil {
		return nil, err
	}
	return s.repo.GetFamily(ctx, familyID, userID)
}

func (s *FamilyService) PhotosByFamily(ctx context.Context, userID, familyID uuid.UUID) ([]*domain.Photo, error) {
	photos, err := s.repo.ListPhotosByFamily(ctx, userID, familyID)
	if err != nil {
		return nil, err
	}
	return normalizePhotos(photos), nil
}

func (s *FamilyService) CreateFamilyGroup(ctx context.Context, userID uuid.UUID, name, description string, familyIDs []uuid.UUID) (*domain.FamilyGroup, error) {
	cleanName := trimSpace(name)
	if cleanName == "" {
		return nil, errors.New("family group name cannot be empty")
	}
	if len(cleanName) > 100 {
		cleanName = cleanName[:100]
	}
	now := time.Now()
	grp := &domain.FamilyGroup{
		ID:          uuid.New(),
		UserID:      userID,
		Name:        cleanName,
		Description: trimSpace(description),
		FamilyIDs:   []uuid.UUID{},
		Families:    []*domain.Family{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateFamilyGroup(ctx, grp); err != nil {
		return nil, err
	}
	for _, fid := range familyIDs {
		if fid != uuid.Nil {
			_ = s.repo.AddFamilyToGroup(ctx, userID, grp.ID, fid)
		}
	}
	if full, err := s.repo.GetFamilyGroup(ctx, grp.ID, userID); err == nil && full != nil {
		return full, nil
	}
	return grp, nil
}

func (s *FamilyService) ListFamilyGroups(ctx context.Context, userID uuid.UUID) ([]*domain.FamilyGroup, error) {
	return s.repo.ListFamilyGroups(ctx, userID)
}

func (s *FamilyService) GetFamilyGroup(ctx context.Context, userID, groupID uuid.UUID) (*domain.FamilyGroup, error) {
	return s.repo.GetFamilyGroup(ctx, groupID, userID)
}

func (s *FamilyService) DeleteFamilyGroup(ctx context.Context, userID, groupID uuid.UUID) error {
	return s.repo.DeleteFamilyGroup(ctx, groupID, userID)
}

func (s *FamilyService) AddFamilyToGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) (*domain.FamilyGroup, error) {
	if err := s.repo.AddFamilyToGroup(ctx, userID, groupID, familyID); err != nil {
		return nil, err
	}
	return s.repo.GetFamilyGroup(ctx, groupID, userID)
}

func (s *FamilyService) RemoveFamilyFromGroup(ctx context.Context, userID, groupID, familyID uuid.UUID) (*domain.FamilyGroup, error) {
	if err := s.repo.RemoveFamilyFromGroup(ctx, userID, groupID, familyID); err != nil {
		return nil, err
	}
	return s.repo.GetFamilyGroup(ctx, groupID, userID)
}

func (s *FamilyService) PhotosByFamilyGroup(ctx context.Context, userID, groupID uuid.UUID) ([]*domain.Photo, error) {
	photos, err := s.repo.ListPhotosByFamilyGroup(ctx, userID, groupID)
	if err != nil {
		return nil, err
	}
	return normalizePhotos(photos), nil
}
