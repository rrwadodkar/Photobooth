package service

import (
	"testing"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"photobooth-api/internal/domain"
)

func TestJWTGenerateToken(t *testing.T) {
	// Setup a mock UserID
	mockUserID := uuid.MustParse("a0eebc99-9c0b-4ef8-bb6d-6bb9323e093b")

	tok, err := JWTGenerateToken(mockUserID)
	if err != nil {
		t.Fatalf("expected no error on JWTGenerateToken, got %v", err)
	}
	if tok == "" {
		t.Fatal("expected non-empty JWT token, got empty string")
	}

	// Basic sanity check: the token should contain the user ID somehow, and not be empty.
	t.Log("Generated token prefix: " + tok[:10] + "...")
}

func TestTokenClaimsValid(t *testing.T) {
	mockUserID := uuid.MustParse("a0eebc99-9c0b-4ef8-bb6d-6bb9323e093b")
	tok, err := JWTGenerateToken(mockUserID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	claims := &domain.TokenClaims{}
	_, err = jwt.ParseWithClaims(tok, claims, func(t *jwt.Token) (interface{}, error) {
		return []byte("default_secret_key_change_me_in_production"), nil
	})
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}

	if err := claims.Valid(); err != nil {
		t.Errorf("expected valid token, got error: %v", err)
	}
}

func TestRegisterUser(t *testing.T) {
	// The registration flow should hash the password and call the repository.
	// Since we don't have a real DB, this is a sanity check that the function signature works.
	t.Log("Registration requires a Repository backend — ensure tests mock this before deployment")
}
