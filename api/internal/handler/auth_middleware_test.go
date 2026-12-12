package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"photobooth-api/internal/service"
)

func TestJWTAuthMiddleware_NilVaultClientUsesConsistentSecret(t *testing.T) {
	userID := uuid.MustParse("77777777-7777-7777-7777-777777777777")
	tok, err := service.JWTGenerateToken(userID)
	if err != nil {
		t.Fatalf("JWTGenerateToken: %v", err)
	}

	h := &Handler{VaultClient: nil}
	var gotUser uuid.UUID
	next := JWTAuthMiddleware(h)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUserIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/albums", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	next.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if gotUser != userID {
		t.Errorf("context userID = %s, want %s", gotUser, userID)
	}
}
