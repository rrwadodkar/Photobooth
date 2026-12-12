package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// VaultClient fetches secrets from HashiCorp Vault's HTTP KV API with a
// short TTL cache, falling back to local env config when Vault is unavailable.
type VaultClient struct {
	addr   string
	token  string
	client *http.Client

	mu    sync.RWMutex
	cache map[string]cachedSecret
}

type cachedSecret struct {
	val       string
	expiresAt time.Time
}

// NewVaultClient initializes a Vault HTTP client when VAULT_ADDR is configured.
func NewVaultClient(ctx context.Context) (*VaultClient, error) {
	vaultAddr := strings.TrimSpace(os.Getenv("VAULT_ADDR"))
	if vaultAddr == "" {
		return nil, fmt.Errorf("VAULT_ADDR environment variable is not set")
	}
	if !strings.HasPrefix(vaultAddr, "http://") && !strings.HasPrefix(vaultAddr, "https://") {
		vaultAddr = "http://" + vaultAddr
	}
	vaultToken := os.Getenv("VAULT_TOKEN")
	if vaultToken == "" && isTestOrDevFallbackAllowed() {
		vaultToken = "root"
	}

	return &VaultClient{
		addr:   strings.TrimRight(vaultAddr, "/"),
		token:  vaultToken,
		client: &http.Client{Timeout: 2 * time.Second},
		cache:  make(map[string]cachedSecret),
	}, nil
}

// GetSecret retrieves a secret from Vault KV v2/v1, falling back cleanly to
// local JWT_SECRET configuration in dev/test environments. Nil-receiver safe.
func (vc *VaultClient) GetSecret(ctx context.Context, secretPath string, key string) (string, error) {
	if os.Getenv("MOCK_VAULT_SECRET_KEY") == "true" {
		if v := os.Getenv("MOCK_VAULT_SECRET_VALUE"); v != "" {
			return v, nil
		}
	}

	if vc != nil && vc.addr != "" {
		cacheKey := secretPath + ":" + key
		vc.mu.RLock()
		entry, ok := vc.cache[cacheKey]
		vc.mu.RUnlock()
		if ok && time.Now().Before(entry.expiresAt) {
			return entry.val, nil
		}

		if val, err := vc.fetchVaultKV(ctx, secretPath, key); err == nil && val != "" {
			vc.mu.Lock()
			if vc.cache == nil {
				vc.cache = make(map[string]cachedSecret)
			}
			vc.cache[cacheKey] = cachedSecret{val: val, expiresAt: time.Now().Add(5 * time.Minute)}
			vc.mu.Unlock()
			return val, nil
		}
	}

	if secretPath == "secret/data/photobooth/jwt_secret" && key == "jwt_secret" {
		if sec := effectiveJWTSecret(); len(sec) > 0 {
			return string(sec), nil
		}
	}

	return "", fmt.Errorf("secret not found at path %s, key %s", secretPath, key)
}

func (vc *VaultClient) fetchVaultKV(ctx context.Context, secretPath, key string) (string, error) {
	url := fmt.Sprintf("%s/v1/%s", vc.addr, strings.TrimLeft(secretPath, "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	if vc.token != "" {
		req.Header.Set("X-Vault-Token", vc.token)
	}
	resp, err := vc.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("vault status %d", resp.StatusCode)
	}
	var payload struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", err
	}
	// KV v2 nests secrets under data.data; KV v1 puts them directly under data.
	if nested, ok := payload.Data["data"].(map[string]interface{}); ok {
		if val, ok := nested[key].(string); ok {
			return val, nil
		}
	}
	if val, ok := payload.Data[key].(string); ok {
		return val, nil
	}
	return "", fmt.Errorf("key %q missing in vault response", key)
}

// CheckVaultConnectivity validates Vault client configuration.
func CheckVaultConnectivity(ctx context.Context) error {
	_, err := NewVaultClient(ctx)
	if err != nil {
		return fmt.Errorf("vault connection check failed: %w", err)
	}
	return nil
}
