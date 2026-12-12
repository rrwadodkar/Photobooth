package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"photobooth-api/internal/ai"
	"photobooth-api/internal/domain"
)

func (h *Handler) getUserAISettings(ctx context.Context, userID uuid.UUID) (*domain.AISettings, error) {
	if h.PersonService == nil {
		return nil, nil
	}
	return h.PersonService.GetAISettings(ctx, userID)
}

func defaultAISettings(userID uuid.UUID) *domain.AISettings {
	provider := ai.NormalizeProvider(os.Getenv("INFERENCE_PROVIDER"))
	baseURL := strings.TrimSpace(os.Getenv("INFERENCE_BASE_URL"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("OLLAMA_HOST"))
	}
	if baseURL == "" {
		baseURL = ai.DefaultBaseURL(provider)
	}
	model := strings.TrimSpace(os.Getenv("INFERENCE_MODEL"))
	if model == "" {
		model = strings.TrimSpace(os.Getenv("OLLAMA_MODEL"))
	}
	if model == "" {
		if provider == "ollama" {
			model = "llava:7b"
		} else {
			model = "auto"
		}
	}
	return &domain.AISettings{
		UserID:            userID,
		Provider:          provider,
		BaseURL:           baseURL,
		Model:             model,
		FallbackProviders: []string{},
		TimeoutSeconds:    180,
		MaxTokens:         256,
		MaxTagsLimit:      25,
	}
}

// GetAISettingsHandler returns the user's saved inference settings (or defaults) plus available providers.
func (h *Handler) GetAISettingsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	settings, err := h.getUserAISettings(r.Context(), userID)
	if err != nil || settings == nil {
		settings = defaultAISettings(userID)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"settings":  settings,
		"providers": ai.SupportedProviders(),
	})
}

// UpdateAISettingsHandler saves the user's local inference backend preferences.
func (h *Handler) UpdateAISettingsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		Provider          string   `json:"provider"`
		BaseURL           string   `json:"base_url"`
		Model             string   `json:"model"`
		APIKey            string   `json:"api_key"`
		ClearAPIKey       bool     `json:"clear_api_key"`
		FallbackProviders []string `json:"fallback_providers"`
		TimeoutSeconds    int      `json:"timeout_seconds"`
		MaxTokens         int      `json:"max_tokens"`
		MaxTagsLimit      *int     `json:"max_tags_limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	provider := ai.NormalizeProvider(req.Provider)
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" && provider != "auto" {
		baseURL = ai.DefaultBaseURL(provider)
	}
	if baseURL != "" {
		if err := ai.ValidateInferenceURL(baseURL); err != nil {
			respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		if provider == "ollama" {
			model = "llava:7b"
		} else {
			model = "auto"
		}
	}

	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" && !req.ClearAPIKey {
		if existing, err := h.getUserAISettings(r.Context(), userID); err == nil && existing != nil {
			apiKey = existing.APIKey
		}
	}

	fallbacks := make([]string, 0, len(req.FallbackProviders))
	seen := map[string]bool{provider: true}
	for _, fp := range req.FallbackProviders {
		norm := ai.NormalizeProvider(fp)
		if norm != "" && norm != "auto" && !seen[norm] {
			seen[norm] = true
			fallbacks = append(fallbacks, norm)
		}
	}

	timeout := req.TimeoutSeconds
	if timeout < 10 {
		timeout = 180
	} else if timeout > 600 {
		timeout = 600
	}
	maxTokens := req.MaxTokens
	if maxTokens < 32 {
		maxTokens = 256
	} else if maxTokens > 4096 {
		maxTokens = 4096
	}
	maxTagsLimit := 25
	if existing, err := h.getUserAISettings(r.Context(), userID); err == nil && existing != nil {
		maxTagsLimit = existing.MaxTagsLimit
	}
	if req.MaxTagsLimit != nil {
		maxTagsLimit = *req.MaxTagsLimit
		if maxTagsLimit < 0 {
			maxTagsLimit = 0
		} else if maxTagsLimit > 100 {
			maxTagsLimit = 100
		}
	}

	settings := &domain.AISettings{
		UserID:            userID,
		Provider:          provider,
		BaseURL:           strings.TrimRight(baseURL, "/"),
		Model:             model,
		APIKey:            apiKey,
		HasAPIKey:         apiKey != "",
		FallbackProviders: fallbacks,
		TimeoutSeconds:    timeout,
		MaxTokens:         maxTokens,
		MaxTagsLimit:      maxTagsLimit,
		UpdatedAt:         time.Now(),
	}
	if err := h.PersonService.UpsertAISettings(r.Context(), settings); err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to save AI settings"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"settings":  settings,
		"providers": ai.SupportedProviders(),
	})
}

// TestAISettingsHandler probes an inference server and returns reachable models.
func (h *Handler) TestAISettingsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var req struct {
		Provider string `json:"provider"`
		BaseURL  string `json:"base_url"`
		APIKey   string `json:"api_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL != "" {
		if err := ai.ValidateInferenceURL(baseURL); err != nil {
			respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" {
		if existing, err := h.getUserAISettings(r.Context(), userID); err == nil && existing != nil {
			// Only reuse stored API key if probing the same host or both endpoints are loopback (prevent key exfiltration SSRF).
			if canReuseSavedAPIKey(existing.BaseURL, baseURL) {
				apiKey = existing.APIKey
			}
		}
	}
	res := ai.ProbeProvider(r.Context(), req.Provider, baseURL, apiKey)
	respondJSON(w, http.StatusOK, res)
}

func isLoopbackHost(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

func canReuseSavedAPIKey(savedURL, targetURL string) bool {
	cleanTarget := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	cleanSaved := strings.TrimRight(strings.TrimSpace(savedURL), "/")
	if cleanTarget == "" || strings.EqualFold(cleanTarget, cleanSaved) {
		return true
	}
	if isLoopbackHost(cleanSaved) && isLoopbackHost(cleanTarget) {
		return true
	}
	uSaved, err1 := url.Parse(cleanSaved)
	uTarget, err2 := url.Parse(cleanTarget)
	if err1 != nil || err2 != nil {
		return false
	}
	return strings.EqualFold(uSaved.Scheme, uTarget.Scheme) && strings.EqualFold(uSaved.Host, uTarget.Host)
}

// GetLibrarySettingsHandler returns the signed-in user's configured library folder
// along with selectable subfolders inside the mounted library root.
func (h *Handler) GetLibrarySettingsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	folder := ""
	if h.AuthService != nil {
		if saved, err := h.AuthService.GetLibraryFolder(r.Context(), userID); err == nil {
			folder = saved
		}
	}

	libraryRoot := ""
	resolved := ""
	folders := []scannerFolderOption{}
	if h.Scanner != nil {
		libraryRoot = h.Scanner.LibraryRoot()
		if rpath, err := h.Scanner.ResolveUserRoot(folder); err == nil {
			resolved = rpath
			if h.Storage != nil {
				h.Storage.AddLibraryRoot(rpath)
			}
		}
		if list, err := h.Scanner.ListSubfolders(); err == nil {
			for _, item := range list {
				folders = append(folders, scannerFolderOption{
					Name:         item.Name,
					Path:         item.Path,
					RelativePath: item.RelativePath,
					ImageCount:   item.ImageCount,
				})
			}
		}
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"folder":        folder,
		"resolved_path": resolved,
		"library_root":  libraryRoot,
		"folders":       folders,
	})
}

type scannerFolderOption struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	RelativePath string `json:"relative_path"`
	ImageCount   int    `json:"image_count"`
}

// UpdateLibrarySettingsHandler validates and saves the signed-in user's library folder.
func (h *Handler) UpdateLibrarySettingsHandler(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r.Context())
	if userID == uuid.Nil {
		respondError(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	if h.AuthService == nil {
		respondError(w, http.StatusServiceUnavailable, map[string]string{"error": "auth service unavailable"})
		return
	}

	var req struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}

	folder := strings.TrimSpace(req.Folder)
	resolved := ""
	if h.Scanner != nil {
		rpath, err := h.Scanner.ResolveUserRoot(folder)
		if err != nil {
			respondError(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		resolved = rpath
		if h.Storage != nil {
			h.Storage.AddLibraryRoot(rpath)
		}
	}

	if err := h.AuthService.SetLibraryFolder(r.Context(), userID, folder); err != nil {
		respondError(w, http.StatusInternalServerError, map[string]string{"error": "failed to save library folder"})
		return
	}

	libraryRoot := ""
	if h.Scanner != nil {
		libraryRoot = h.Scanner.LibraryRoot()
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"folder":        folder,
		"resolved_path": resolved,
		"library_root":  libraryRoot,
	})
}
