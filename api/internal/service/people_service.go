package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

// PersonService manages people (the directory users tag photos with).
type PersonService struct {
	repo repository.Repository
}

func NewPersonService(repo repository.Repository) *PersonService {
	return &PersonService{repo: repo}
}

func (s *PersonService) CreatePerson(ctx context.Context, userID uuid.UUID, name string) (*domain.Person, error) {
	name = trimSpace(name)
	if name == "" {
		return nil, errors.New("person name cannot be empty")
	}
	if len(name) > 100 {
		name = name[:100]
	}
	person := &domain.Person{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      name,
		CreatedAt: time.Now(),
	}
	if err := s.repo.CreatePerson(ctx, person); err != nil {
		return nil, err
	}
	return person, nil
}

func (s *PersonService) ListPeople(ctx context.Context, userID uuid.UUID) ([]*domain.Person, error) {
	return s.repo.ListPeople(ctx, userID)
}
func (s *PersonService) GetPerson(ctx context.Context, id, userID uuid.UUID) (*domain.Person, error) {
	return s.repo.GetPerson(ctx, id, userID)
}

func (s *PersonService) DeletePerson(ctx context.Context, id, userID uuid.UUID) error {
	return s.repo.DeletePerson(ctx, id, userID)
}

func (s *PersonService) RenamePerson(ctx context.Context, id, userID uuid.UUID, name string) (*domain.Person, error) {
	name = trimSpace(name)
	if name == "" {
		return nil, errors.New("person name cannot be empty")
	}
	if len(name) > 100 {
		name = name[:100]
	}
	return s.repo.UpdatePerson(ctx, id, userID, name)
}

func (s *PersonService) MergePeople(ctx context.Context, userID, sourceID, targetID uuid.UUID) error {
	if sourceID == uuid.Nil || targetID == uuid.Nil || sourceID == targetID {
		return errors.New("distinct source_id and target_id are required")
	}
	return s.repo.MergePeople(ctx, userID, sourceID, targetID)
}

func (s *PersonService) GetAISettings(ctx context.Context, userID uuid.UUID) (*domain.AISettings, error) {
	return s.repo.GetAISettings(ctx, userID)
}

func (s *PersonService) UpsertAISettings(ctx context.Context, settings *domain.AISettings) error {
	return s.repo.UpsertAISettings(ctx, settings)
}

func trimSpace(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
