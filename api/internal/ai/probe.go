package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var blockedInfraHosts = map[string]bool{
	"vault":    true,
	"redis":    true,
	"db":       true,
	"postgres": true,
	"migrate":  true,
	"api":      true,
	"frontend": true,
}

// ValidateInferenceURL rejects non-HTTP schemes, embedded credentials, Docker
// control-plane hostnames, and link-local/cloud-metadata IP ranges (SSRF guard).
func ValidateInferenceURL(rawURL string) error {
	clean := strings.TrimSpace(rawURL)
	if clean == "" {
		return nil
	}
	u, err := url.Parse(clean)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("base_url must use http:// or https://")
	}
	if u.User != nil {
		return errors.New("base_url must not contain embedded credentials")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" {
		return errors.New("base_url host cannot be empty")
	}
	if blockedInfraHosts[host] {
		return fmt.Errorf("base_url host %q is restricted", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedSSRFIP(ip) {
			return fmt.Errorf("base_url IP %q is restricted", ip.String())
		}
		return nil
	}
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if isBlockedSSRFIP(ip) {
				return fmt.Errorf("base_url resolves to restricted IP %q", ip.String())
			}
		}
	}
	return nil
}

func isBlockedSSRFIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return true
	}
	// Block AWS/GCP/Azure metadata IPv4 169.254.169.254 and AWS IPv6 fd00:ec2::254
	if strings.EqualFold(ip.String(), "fd00:ec2::254") {
		return true
	}
	return false
}

// ProviderInfo describes a supported inference provider and its defaults.
type ProviderInfo struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	DefaultBaseURL string `json:"default_base_url"`
	DefaultModel   string `json:"default_model"`
	Description    string `json:"description"`
}

// SupportedProviders returns the catalog of inference backends exposed to the UI.
func SupportedProviders() []ProviderInfo {
	return []ProviderInfo{
		{
			ID:             "ollama",
			Label:          "Ollama",
			DefaultBaseURL: "http://host.docker.internal:11434",
			DefaultModel:   "llava:7b",
			Description:    "Local Ollama server (/api/generate)",
		},
		{
			ID:             "lmstudio",
			Label:          "LM Studio",
			DefaultBaseURL: "http://host.docker.internal:1234/v1",
			DefaultModel:   "auto",
			Description:    "LM Studio local OpenAI-compatible vision server",
		},
		{
			ID:             "llamacpp",
			Label:          "llama.cpp",
			DefaultBaseURL: "http://host.docker.internal:8081/v1",
			DefaultModel:   "auto",
			Description:    "llama.cpp llama-server multimodal endpoint",
		},
		{
			ID:             "vllm",
			Label:          "vLLM",
			DefaultBaseURL: "http://host.docker.internal:8000/v1",
			DefaultModel:   "auto",
			Description:    "vLLM OpenAI-compatible vision server",
		},
		{
			ID:             "localai",
			Label:          "LocalAI",
			DefaultBaseURL: "http://host.docker.internal:8080/v1",
			DefaultModel:   "auto",
			Description:    "LocalAI OpenAI-compatible server",
		},
		{
			ID:             "openai_compatible",
			Label:          "Custom OpenAI-Compatible",
			DefaultBaseURL: "http://host.docker.internal:1234/v1",
			DefaultModel:   "auto",
			Description:    "Any OpenAI /v1/chat/completions vision endpoint (Jan, KoboldCpp, etc.)",
		},
		{
			ID:             "auto",
			Label:          "Auto (Try Local Backends)",
			DefaultBaseURL: "",
			DefaultModel:   "auto",
			Description:    "Automatically tries Ollama, LM Studio, and llama.cpp in order",
		},
	}
}

// NormalizeProvider maps user/UI aliases to canonical provider IDs.
func NormalizeProvider(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "ollama":
		return "ollama"
	case "lmstudio", "lm_studio", "lm-studio":
		return "lmstudio"
	case "llamacpp", "llama_cpp", "llama-cpp", "llama.cpp", "llama-server":
		return "llamacpp"
	case "vllm":
		return "vllm"
	case "localai":
		return "localai"
	case "auto":
		return "auto"
	case "openai", "openai_compatible", "openai-compatible", "jan", "koboldcpp", "custom":
		return "openai_compatible"
	default:
		return "openai_compatible"
	}
}

// DefaultBaseURL returns the default base URL for a canonical provider ID.
func DefaultBaseURL(provider string) string {
	for _, p := range SupportedProviders() {
		if p.ID == provider {
			return p.DefaultBaseURL
		}
	}
	return "http://host.docker.internal:1234/v1"
}

// ProbeResult summarizes reachability and discovered models for a provider.
type ProbeResult struct {
	OK       bool     `json:"ok"`
	Provider string   `json:"provider"`
	BaseURL  string   `json:"base_url"`
	Models   []string `json:"models"`
	Error    string   `json:"error,omitempty"`
}

// ProbeProvider checks whether the configured local inference server responds
// and lists available model IDs.
func ProbeProvider(ctx context.Context, provider, baseURL, apiKey string) ProbeResult {
	norm := NormalizeProvider(provider)
	if norm == "auto" {
		for _, candidate := range []string{"ollama", "lmstudio", "llamacpp"} {
			res := probeSingle(ctx, candidate, DefaultBaseURL(candidate), apiKey)
			if res.OK {
				return res
			}
		}
		return ProbeResult{
			OK:       false,
			Provider: "auto",
			Models:   []string{},
			Error:    "No local inference servers responded (checked Ollama, LM Studio, llama.cpp)",
		}
	}
	resolvedURL := strings.TrimSpace(baseURL)
	if resolvedURL == "" {
		resolvedURL = DefaultBaseURL(norm)
	}
	return probeSingle(ctx, norm, resolvedURL, apiKey)
}

func probeSingle(ctx context.Context, provider, baseURL, apiKey string) ProbeResult {
	clean := strings.TrimRight(baseURL, "/")
	out := ProbeResult{Provider: provider, BaseURL: clean, Models: []string{}}
	if clean == "" {
		out.Error = "base_url is required"
		return out
	}
	if err := ValidateInferenceURL(clean); err != nil {
		out.Error = err.Error()
		return out
	}

	probeURL := ""
	isOllamaNative := provider == "ollama" && !strings.HasSuffix(clean, "/v1")
	if isOllamaNative {
		probeURL = clean + "/api/tags"
	} else if strings.HasSuffix(clean, "/models") {
		probeURL = clean
	} else if strings.HasSuffix(clean, "/v1") {
		probeURL = clean + "/models"
	} else {
		probeURL = clean + "/v1/models"
	}

	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(c, http.MethodGet, probeURL, nil)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		out.Error = fmt.Sprintf("server returned HTTP %d", resp.StatusCode)
		return out
	}

	if isOllamaNative {
		var payload struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err == nil {
			for _, m := range payload.Models {
				if m.Name != "" {
					out.Models = append(out.Models, m.Name)
				}
			}
		}
	} else {
		var payload struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&payload); err == nil {
			for _, m := range payload.Data {
				if m.ID != "" {
					out.Models = append(out.Models, m.ID)
				}
			}
		}
	}

	out.OK = true
	return out
}
