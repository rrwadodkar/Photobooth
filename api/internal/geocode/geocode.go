package geocode

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

var (
	cache      = make(map[string]string)
	cacheMu    sync.RWMutex
	httpClient = &http.Client{Timeout: 10 * time.Second}
)

// ReverseGeocode returns a concise address for the given coordinates using
// OpenStreetMap Nominatim (free, no API key required).
func ReverseGeocode(ctx context.Context, lat, lng float64) (string, error) {
	cacheKey := fmt.Sprintf("%.3f,%.3f", lat, lng)

	cacheMu.RLock()
	if val, ok := cache[cacheKey]; ok {
		cacheMu.RUnlock()
		return val, nil
	}
	cacheMu.RUnlock()

	url := fmt.Sprintf("https://nominatim.openstreetmap.org/reverse?format=json&lat=%.6f&lon=%.6f&zoom=18", lat, lng)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "photobooth-api/1.0")

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("nominatim reverse geocode failed: status %d", resp.StatusCode)
	}

	var result struct {
		Address *struct {
			City         string `json:"city,omitempty"`
			Town         string `json:"town,omitempty"`
			Village      string `json:"village,omitempty"`
			Municipality string `json:"municipality,omitempty"`
			State        string `json:"state,omitempty"`
			Country      string `json:"country,omitempty"`
		} `json:"address,omitempty"`
		DisplayName string `json:"display_name,omitempty"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}

	var address string
	if result.Address != nil {
		if result.Address.City != "" {
			address = result.Address.City
		} else if result.Address.Town != "" {
			address = result.Address.Town
		} else if result.Address.Village != "" {
			address = result.Address.Village
		} else if result.Address.Municipality != "" {
			address = result.Address.Municipality
		}
		if result.Address.State != "" && address != "" {
			address += ", " + result.Address.State
		}
		if result.Address.Country != "" && address != "" {
			address += ", " + result.Address.Country
		}
	}
	if address == "" && result.DisplayName != "" {
		address = result.DisplayName
	}

	cacheMu.Lock()
	cache[cacheKey] = address
	cacheMu.Unlock()

	return address, nil
}
