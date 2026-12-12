package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

// AlbumService handles business logic for Album operations.
type AlbumService struct {
	repo repository.Repository
}

func NewAlbumService(repo repository.Repository) *AlbumService {
	return &AlbumService{
		repo: repo,
	}
}

// CreateAlbum creates a new album for a user.
func (s *AlbumService) CreateAlbum(ctx context.Context, userID uuid.UUID, title, description string) (*domain.Album, error) {
	if title == "" {
		return nil, errors.New("album title cannot be empty")
	}

	// 1. Create the domain model instance
	album := &domain.Album{
		ID:          uuid.New(),
		UserID:      userID,
		Title:       title,
		Description: description,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	// 2. Call repository to save to DB
	err := s.repo.CreateAlbum(ctx, album)
	if err != nil {
		return nil, err
	}

	return album, nil
}

// GetAlbumsByUserID retrieves all albums belonging to a specific user.
func (s *AlbumService) GetAlbumsByUserID(ctx context.Context, userID uuid.UUID) ([]*domain.Album, error) {
	return s.repo.GetAlbumsByUserID(ctx, userID)
}

// GetAlbumByIDForUser retrieves an album only if owned by userID.
func (s *AlbumService) GetAlbumByIDForUser(ctx context.Context, albumID, userID uuid.UUID) (*domain.Album, error) {
	album, err := s.repo.GetAlbumByID(ctx, albumID)
	if err != nil || album == nil || album.UserID != userID {
		return nil, errors.New("album not found")
	}
	return album, nil
}

// UpdateAlbum updates an existing album's details.
func (s *AlbumService) UpdateAlbum(ctx context.Context, albumID uuid.UUID, userID uuid.UUID, title *string, description *string) (*domain.Album, error) {
	// 1. Validate ownership (Check if albumID belongs to userID)
	album, err := s.repo.GetAlbumByID(ctx, albumID)
	if err != nil {
		return nil, err
	}
	if album.UserID != userID {
		return nil, errors.New("unauthorized access")
	}

	// 2. Update logic
	if title != nil {
		album.Title = *title
	}
	if description != nil {
		album.Description = *description
	}
	album.UpdatedAt = time.Now()

	err = s.repo.UpdateAlbum(ctx, album)
	if err != nil {
		return nil, err
	}

	return album, nil
}

// DeleteAlbum deletes an album by ID and ensures cascading cleanup (photos).
func (s *AlbumService) DeleteAlbum(ctx context.Context, albumID uuid.UUID, userID uuid.UUID) error {
	// 1. Validate ownership
	album, err := s.repo.GetAlbumByID(ctx, albumID)
	if err != nil {
		return err
	}
	if album.UserID != userID {
		return errors.New("unauthorized access")
	}

	// 2. Delete the record
	return s.repo.DeleteAlbum(ctx, albumID, userID)
}

// CreateShare creates or returns an existing public share token for an album owned by userID.
func (s *AlbumService) CreateShare(ctx context.Context, albumID, userID uuid.UUID) (*domain.AlbumShare, error) {
	album, err := s.repo.GetAlbumByID(ctx, albumID)
	if err != nil {
		return nil, err
	}
	if album.UserID != userID {
		return nil, errors.New("unauthorized access")
	}
	existing, err := s.repo.ListAlbumShares(ctx, albumID, userID)
	if err == nil && len(existing) > 0 {
		for _, sh := range existing {
			if sh.ExpiresAt == nil || sh.ExpiresAt.After(time.Now()) {
				return sh, nil
			}
		}
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	share := &domain.AlbumShare{
		ID:        uuid.New(),
		AlbumID:   albumID,
		UserID:    userID,
		Token:     hex.EncodeToString(buf),
		CreatedAt: time.Now(),
	}
	if err := s.repo.CreateAlbumShare(ctx, share); err != nil {
		return nil, err
	}
	return share, nil
}

// GetSharedAlbum resolves a share token and returns the album and its active photos.
func (s *AlbumService) GetSharedAlbum(ctx context.Context, token string) (*domain.Album, []*domain.Photo, error) {
	share, err := s.repo.GetAlbumShareByToken(ctx, token)
	if err != nil {
		return nil, nil, errors.New("share link not found")
	}
	if share.ExpiresAt != nil && share.ExpiresAt.Before(time.Now()) {
		return nil, nil, errors.New("share link expired")
	}
	album, err := s.repo.GetAlbumByID(ctx, share.AlbumID)
	if err != nil {
		return nil, nil, err
	}
	photos, err := s.repo.GetPhotosByAlbumID(ctx, album.ID)
	if err != nil {
		return nil, nil, err
	}
	return album, photos, nil
}

// RevokeShare removes all public share links for an album owned by userID.
func (s *AlbumService) RevokeShare(ctx context.Context, albumID, userID uuid.UUID) error {
	album, err := s.repo.GetAlbumByID(ctx, albumID)
	if err != nil {
		return err
	}
	if album.UserID != userID {
		return errors.New("unauthorized access")
	}
	return s.repo.DeleteAlbumShare(ctx, albumID, userID)
}
