package handler

import (
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type rateBucket struct {
	count   int
	resetAt time.Time
}

// RateLimiter applies an in-memory per-IP fixed-window limit for auth and public endpoints.
type RateLimiter struct {
	mu      sync.Mutex
	maxReq  int
	window  time.Duration
	buckets map[string]*rateBucket
}

// NewRateLimiter creates a per-IP rate limiter allowing maxReq requests per window.
func NewRateLimiter(maxReq int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		maxReq:  maxReq,
		window:  window,
		buckets: make(map[string]*rateBucket),
	}
}

// Allow reports whether key (typically client IP) is within the rate limit.
func (rl *RateLimiter) Allow(key string) bool {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if len(rl.buckets) > 4096 {
		for k, b := range rl.buckets {
			if now.After(b.resetAt) {
				delete(rl.buckets, k)
			}
		}
	}

	b, ok := rl.buckets[key]
	if !ok || now.After(b.resetAt) {
		rl.buckets[key] = &rateBucket{count: 1, resetAt: now.Add(rl.window)}
		return true
	}
	if b.count >= rl.maxReq {
		return false
	}
	b.count++
	return true
}

// Middleware wraps an http.Handler with per-IP rate limiting.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rl != nil && !rl.Allow(clientIP(r)) {
			respondError(w, http.StatusTooManyRequests, map[string]string{"error": "too many requests, please slow down"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isTrustedProxy(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

// clientIP extracts the client IP from RemoteAddr, honoring X-Forwarded-For / X-Real-IP
// ONLY when the immediate TCP peer is a trusted reverse proxy (e.g. Docker nginx),
// and reading the rightmost untrusted hop to defeat header spoofing.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		host = r.RemoteAddr
	}
	if !isTrustedProxy(r.RemoteAddr) {
		return host
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if ip := net.ParseIP(candidate); ip != nil && !ip.IsLoopback() && !ip.IsPrivate() {
				return candidate
			}
		}
		if last := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(last) != nil {
			return last
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(xri) != nil {
		return xri
	}
	return host
}

func isAllowedCORSOrigin(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	if r != nil && strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, entry := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
		clean := strings.TrimRight(strings.TrimSpace(entry), "/")
		if clean != "" && strings.EqualFold(clean, strings.TrimRight(origin, "/")) {
			return true
		}
	}
	// Built-in local dev / UI origins
	switch strings.ToLower(strings.TrimRight(origin, "/")) {
	case "http://localhost:3000", "http://127.0.0.1:3000", "http://localhost:5173", "http://127.0.0.1:5173":
		return true
	}
	return false
}

// SecurityAndCORSMiddleware adds standard security headers and handles allowlisted CORS preflight.
func SecurityAndCORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
		if origin := r.Header.Get("Origin"); origin != "" && isAllowedCORSOrigin(origin, r) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
