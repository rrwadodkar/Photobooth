package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"

	"photobooth-api/internal/domain"
	"photobooth-api/internal/repository"
	"photobooth-api/internal/scanner"
	"photobooth-api/internal/service"
)

type settingsStubRepo struct {
	repository.Repository
	stored  map[uuid.UUID]*domain.AISettings
	folders map[uuid.UUID]string
}

func (r *settingsStubRepo) GetUserByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return &domain.User{ID: id, LibraryFolder: r.folders[id]}, nil
}

func (r *settingsStubRepo) UpdateUserLibraryFolder(ctx context.Context, userID uuid.UUID, folder string) error {
	if r.folders == nil {
		r.folders = map[uuid.UUID]string{}
	}
	r.folders[userID] = folder
	return nil
}

func (r *settingsStubRepo) GetAISettings(ctx context.Context, userID uuid.UUID) (*domain.AISettings, error) {
	s, ok := r.stored[userID]
	if !ok {
		return nil, sql.ErrNoRows
	}
	copyVal := *s
	return &copyVal, nil
}

func (r *settingsStubRepo) UpsertAISettings(ctx context.Context, s *domain.AISettings) error {
	copyVal := *s
	r.stored[s.UserID] = &copyVal
	return nil
}

func TestAISettingsHandlers_GetUpdateKeepAndClearKeyAndTest(t *testing.T) {
	userID := uuid.New()
	repo := &settingsStubRepo{stored: make(map[uuid.UUID]*domain.AISettings)}
	h := &Handler{PersonService: service.NewPersonService(repo)}

	// 1. GET defaults before saving
	greq := httptest.NewRequest(http.MethodGet, "/api/v1/settings/ai", nil)
	greq = greq.WithContext(context.WithValue(greq.Context(), userIDContextKey, userID))
	grec := httptest.NewRecorder()
	h.GetAISettingsHandler(grec, greq)
	if grec.Code != http.StatusOK {
		t.Fatalf("GET /settings/ai status = %d", grec.Code)
	}

	// 2. PUT settings with API key (must not echo raw api_key in JSON, but set has_api_key=true)
	preq := httptest.NewRequest(
		http.MethodPut,
		"/api/v1/settings/ai",
		bytes.NewBufferString(`{"provider":"llama.cpp","base_url":"http://localhost:8081/v1","model":"auto","api_key":"secret123","fallback_providers":["lmstudio","ollama"]}`),
	)
	preq = preq.WithContext(context.WithValue(preq.Context(), userIDContextKey, userID))
	prec := httptest.NewRecorder()
	h.UpdateAISettingsHandler(prec, preq)
	if prec.Code != http.StatusOK {
		t.Fatalf("PUT /settings/ai status = %d (%s)", prec.Code, prec.Body.String())
	}
	if bytes.Contains(prec.Body.Bytes(), []byte("secret123")) {
		t.Fatal("raw api_key must not be serialized in response")
	}
	var putBody struct {
		Settings domain.AISettings `json:"settings"`
	}
	_ = json.Unmarshal(prec.Body.Bytes(), &putBody)
	if putBody.Settings.Provider != "llamacpp" || !putBody.Settings.HasAPIKey || len(putBody.Settings.FallbackProviders) != 2 {
		t.Fatalf("unexpected settings response: %+v", putBody.Settings)
	}

	// 3. PUT without api_key keeps saved key
	preq2 := httptest.NewRequest(
		http.MethodPut,
		"/api/v1/settings/ai",
		bytes.NewBufferString(`{"provider":"lmstudio","base_url":"http://localhost:1234/v1","model":"qwen2-vl"}`),
	)
	preq2 = preq2.WithContext(context.WithValue(preq2.Context(), userIDContextKey, userID))
	prec2 := httptest.NewRecorder()
	h.UpdateAISettingsHandler(prec2, preq2)
	if prec2.Code != http.StatusOK || repo.stored[userID].APIKey != "secret123" {
		t.Fatalf("expected saved API key to be preserved, got %q", repo.stored[userID].APIKey)
	}

	// 4. Test connection against mock LM Studio server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret123" {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen2-vl"}]}`))
	}))
	defer srv.Close()

	treq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/settings/ai/test",
		bytes.NewBufferString(`{"provider":"lmstudio","base_url":"`+srv.URL+`"}`),
	)
	treq = treq.WithContext(context.WithValue(treq.Context(), userIDContextKey, userID))
	trec := httptest.NewRecorder()
	h.TestAISettingsHandler(trec, treq)
	if trec.Code != http.StatusOK {
		t.Fatalf("POST /settings/ai/test status = %d", trec.Code)
	}
	var testRes map[string]interface{}
	_ = json.Unmarshal(trec.Body.Bytes(), &testRes)
	if testRes["ok"] != true {
		t.Fatalf("expected probe ok=true, got %+v", testRes)
	}
}

func TestLibrarySettingsHandlers_GetUpdateAndRejectTraversal(t *testing.T) {
	userID := uuid.New()
	libRoot := t.TempDir()
	sub := filepath.Join(libRoot, "MyPhotos")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	repo := &settingsStubRepo{
		stored:  make(map[uuid.UUID]*domain.AISettings),
		folders: make(map[uuid.UUID]string),
	}
	sc := scanner.New(repo, nil, nil, scanner.Config{LibraryRoot: libRoot})
	h := &Handler{
		AuthService: service.NewAuthService(repo),
		Scanner:     sc,
	}

	// 1. PUT valid subfolder
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings/library", bytes.NewBufferString(`{"folder":"MyPhotos"}`))
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, userID))
	rec := httptest.NewRecorder()
	h.UpdateLibrarySettingsHandler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /settings/library = %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. GET returns persisted folder and selectable folder options
	greq := httptest.NewRequest(http.MethodGet, "/api/v1/settings/library", nil)
	greq = greq.WithContext(context.WithValue(greq.Context(), userIDContextKey, userID))
	grec := httptest.NewRecorder()
	h.GetLibrarySettingsHandler(grec, greq)
	if grec.Code != http.StatusOK {
		t.Fatalf("GET /settings/library = %d", grec.Code)
	}
	var payload map[string]interface{}
	_ = json.Unmarshal(grec.Body.Bytes(), &payload)
	if payload["folder"] != "MyPhotos" {
		t.Fatalf("expected folder=MyPhotos, got %+v", payload)
	}

	// 3. Reject traversal outside LibraryRoot
	badReq := httptest.NewRequest(http.MethodPut, "/api/v1/settings/library", bytes.NewBufferString(`{"folder":"../outside"}`))
	badReq = badReq.WithContext(context.WithValue(badReq.Context(), userIDContextKey, userID))
	badRec := httptest.NewRecorder()
	h.UpdateLibrarySettingsHandler(badRec, badReq)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on traversal, got %d", badRec.Code)
	}
}
