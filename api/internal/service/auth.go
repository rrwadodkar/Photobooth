package service

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
)

var jwtSecret = []byte(os.Getenv("JWT_SECRET"))

var devFallbackSecret = []byte("default_secret_key_change_me_in_production")

func isTestOrDevFallbackAllowed() bool {
	return flag.Lookup("test.v") != nil || os.Getenv("ALLOW_DEV_DEFAULTS") == "true"
}

func effectiveJWTSecret() []byte {
	if len(jwtSecret) > 0 {
		return jwtSecret
	}
	if isTestOrDevFallbackAllowed() {
		return devFallbackSecret
	}
	return nil
}

// TokenClaims aliases domain.TokenClaims so signing and middleware share one struct.
type TokenClaims = domain.TokenClaims

// JWTGenerateToken creates a 24h full-access JWT for the given user ID.
func JWTGenerateToken(userID uuid.UUID) (string, error) {
	return generateJWTWithScope(userID, "", 24*time.Hour)
}

// JWTGenerateMediaToken creates a 1h scoped JWT valid only for reading photo/tag media.
func JWTGenerateMediaToken(userID uuid.UUID) (string, error) {
	return generateJWTWithScope(userID, "media", 1*time.Hour)
}

func generateJWTWithScope(userID uuid.UUID, scope string, ttl time.Duration) (string, error) {
	secret := effectiveJWTSecret()
	if len(secret) == 0 {
		return "", errors.New("JWT_SECRET is not configured")
	}
	expirationTime := time.Now().Add(ttl)
	claims := &TokenClaims{
		UserID: userID,
		Scope:  scope,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expirationTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString(secret)
	if err != nil {
		return "", err
	}
	return tokenString, nil
}

// AuthService handles business logic for Auth operations.
type AuthService struct {
	repo repository.Repository
}

func NewAuthService(repo repository.Repository) *AuthService {
	return &AuthService{
		repo: repo,
	}
}

// RegisterUser registers a new user.
func (s *AuthService) RegisterUser(ctx context.Context, req domain.RegisterRequest) (*domain.User, error) {
	// Check if user already exists
	existingUser, err := s.repo.GetUserByUsername(ctx, req.Username)
	if err == nil && existingUser != nil {
		return nil, fmt.Errorf("username %q already taken", req.Username)
	}

	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	user := &domain.User{
		ID:           uuid.New(),
		Username:     req.Username,
		Email:        req.Email,
		PasswordHash: string(hashedPassword),
		IsActive:     true,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	if err := s.repo.CreateUser(ctx, user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	return user, nil
}

// LoginUser authenticates a user and returns a token.
func (s *AuthService) LoginUser(ctx context.Context, username, password string) (string, error) {
	tok, _, err := s.LoginUserWithMedia(ctx, username, password)
	return tok, err
}

// LoginUserWithMedia authenticates a user and returns both a session token and a 1h media-only token.
func (s *AuthService) LoginUserWithMedia(ctx context.Context, username, password string) (string, string, error) {
	user, err := s.repo.GetUserByLogin(ctx, username)
	if err != nil {
		return "", "", fmt.Errorf("invalid credentials")
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	if err != nil {
		return "", "", fmt.Errorf("invalid credentials")
	}

	sessionTok, err := JWTGenerateToken(user.ID)
	if err != nil {
		return "", "", err
	}
	mediaTok, err := JWTGenerateMediaToken(user.ID)
	if err != nil {
		return sessionTok, "", nil
	}
	return sessionTok, mediaTok, nil
}

// GetLibraryFolder returns the user's configured mounted library folder preference.
func (s *AuthService) GetLibraryFolder(ctx context.Context, userID uuid.UUID) (string, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return u.LibraryFolder, nil
}

// SetLibraryFolder saves the user's custom mounted library folder preference.
func (s *AuthService) SetLibraryFolder(ctx context.Context, userID uuid.UUID, folder string) error {
	return s.repo.UpdateUserLibraryFolder(ctx, userID, folder)
}
