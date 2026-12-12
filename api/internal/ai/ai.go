// Package ai enqueues image-analysis jobs to the ai-worker over a plain Redis
// list and retrieves results from a result hash. This mirrors the worker's
// protocol in ai_worker/main.py (JSON jobs on "ai_tasks", results in "ai:results").
package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	queueKey       = "ai_tasks"
	facesQueueKey  = "ai_tasks:faces"
	sceneQueueKey  = "ai_tasks:scene"
	videoQueueKey  = "ai_tasks:video"
	resultsKey     = "ai:results"
	resultPrefix   = "ai:result:"
	defaultTimeout = 5 * time.Second
)

// Client talks to the ai-worker via Redis.
type Client struct {
	rdb *redis.Client
}

// NewClient builds a Redis-backed AI client (honoring optional REDIS_PASSWORD).
func NewClient(addr string) *Client {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: os.Getenv("REDIS_PASSWORD"),
	})
	return &Client{rdb: rdb}
}

// Redis exposes the underlying client for security/session revocation checks when configured.
func (c *Client) Redis() *redis.Client {
	if c == nil {
		return nil
	}
	return c.rdb
}

// SetJobOwner records which user enqueued jobID so status polling enforces tenant isolation.
func (c *Client) SetJobOwner(ctx context.Context, jobID, userID string) {
	if c == nil || c.rdb == nil || jobID == "" || userID == "" {
		return
	}
	_ = c.rdb.Set(ctx, "ai:owner:"+jobID, userID, 24*time.Hour).Err()
}

// IsJobOwnedBy checks whether jobID was enqueued by userID (fail closed if missing/mismatched).
func (c *Client) IsJobOwnedBy(ctx context.Context, jobID, userID string) bool {
	if c == nil || c.rdb == nil || jobID == "" || userID == "" {
		return false
	}
	owner, err := c.rdb.Get(ctx, "ai:owner:"+jobID).Result()
	return err == nil && owner == userID
}

func tokenHashKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "auth:revoked:" + hex.EncodeToString(sum[:])
}

// RevokeToken stores a SHA-256 token digest in Redis until ttl expires so logged-out JWTs cannot be reused.
func (c *Client) RevokeToken(ctx context.Context, token string, ttl time.Duration) {
	if c == nil || c.rdb == nil || token == "" || ttl <= 0 {
		return
	}
	_ = c.rdb.Set(ctx, tokenHashKey(token), "1", ttl).Err()
}

// IsTokenRevoked reports whether token was explicitly logged out before expiry.
func (c *Client) IsTokenRevoked(ctx context.Context, token string) bool {
	if c == nil || c.rdb == nil || token == "" {
		return false
	}
	n, err := c.rdb.Exists(ctx, tokenHashKey(token)).Result()
	return err == nil && n > 0
}

// Ping verifies Redis connectivity for readiness checks.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.rdb == nil {
		return errors.New("redis client not initialized")
	}
	return c.rdb.Ping(ctx).Err()
}

func queueForTask(taskType string) string {
	switch taskType {
	case "detect_faces":
		return facesQueueKey
	case "scene", "faces":
		return sceneQueueKey
	case "generate_video":
		return videoQueueKey
	default:
		return queueKey
	}
}

// Enqueue pushes a job to the appropriate Redis queue and returns its job_id.
func (c *Client) Enqueue(ctx context.Context, taskType, imageB64 string, opts ...EnqueueOption) (string, error) {
	jobID := newJobID()
	payload := map[string]interface{}{
		"job_id":    jobID,
		"task_type": taskType,
		"image_b64": imageB64,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(payload)
		}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if err := c.rdb.RPush(ctx, queueForTask(taskType), string(b)).Err(); err != nil {
		return "", err
	}
	return jobID, nil
}

// InferenceConfig holds per-job local/OpenAI-compatible inference overrides.
type InferenceConfig struct {
	Provider          string   `json:"provider,omitempty"`
	BaseURL           string   `json:"base_url,omitempty"`
	Model             string   `json:"model,omitempty"`
	APIKey            string   `json:"api_key,omitempty"`
	FallbackProviders []string `json:"fallback_providers,omitempty"`
	TimeoutSeconds    int      `json:"timeout_seconds,omitempty"`
	MaxTokens         int      `json:"max_tokens,omitempty"`
}

// EnqueueOption customizes optional job metadata (e.g. inference provider or model override).
type EnqueueOption func(payload map[string]interface{})

// WithProvider overrides the AI worker inference provider for a single job.
func WithProvider(provider string) EnqueueOption {
	return func(payload map[string]interface{}) {
		if provider != "" {
			payload["provider"] = provider
		}
	}
}

// WithModel overrides the AI worker model name for a single job.
func WithModel(model string) EnqueueOption {
	return func(payload map[string]interface{}) {
		if model != "" {
			payload["model"] = model
		}
	}
}

// WithConfig attaches a full InferenceConfig override to the queued job.
func WithConfig(cfg *InferenceConfig) EnqueueOption {
	return func(payload map[string]interface{}) {
		if cfg != nil {
			payload["config"] = cfg
		}
	}
}

// newJobID generates a unique job id.
func newJobID() string {
	return fmt.Sprintf("job-%d-%d", time.Now().UnixNano(), rand.Int63())
}

// Result is the stored outcome of a job.
type Result struct {
	Status  string          `json:"status"`
	Message string          `json:"message,omitempty"`
	Scene   json.RawMessage `json:"scene,omitempty"`
	Faces   json.RawMessage `json:"faces,omitempty"`
	Video   json.RawMessage `json:"video,omitempty"`
}

// VideoOptions controls memory reel rendering inside ai-worker.
type VideoOptions struct {
	Title           string  `json:"title,omitempty"`
	Subtitle        string  `json:"subtitle,omitempty"`
	Theme           string  `json:"theme,omitempty"`
	SecondsPerPhoto float64 `json:"seconds_per_photo,omitempty"`
}

// VideoResult is the decoded payload returned by a `generate_video` worker job.
type VideoResult struct {
	VideoB64        string  `json:"video_b64"`
	DurationSeconds float64 `json:"duration_seconds"`
	FrameCount      int     `json:"frame_count"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	Format          string  `json:"format"`
}

// Run enqueues a task and blocks until the worker produces a result (or the timeout fires).
func (c *Client) Run(ctx context.Context, taskType, imageB64 string, timeout time.Duration) (*Result, error) {
	return c.RunWithOptions(ctx, taskType, imageB64, timeout)
}

// RunWithOptions enqueues a task with optional job overrides and waits for the result.
func (c *Client) RunWithOptions(ctx context.Context, taskType, imageB64 string, timeout time.Duration, opts ...EnqueueOption) (*Result, error) {
	jobID, err := c.Enqueue(ctx, taskType, imageB64, opts...)
	if err != nil {
		return nil, err
	}
	return c.waitForResult(ctx, taskType, jobID, timeout)
}

// RunVideo enqueues a multi-image `generate_video` job and waits for the rendered MP4.
func (c *Client) RunVideo(ctx context.Context, imagesB64 []string, opts VideoOptions, timeout time.Duration) (*VideoResult, error) {
	jobID := newJobID()
	payload := map[string]interface{}{
		"job_id":        jobID,
		"task_type":     "generate_video",
		"images_b64":    imagesB64,
		"video_options": opts,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if err := c.rdb.RPush(ctx, videoQueueKey, string(b)).Err(); err != nil {
		return nil, err
	}
	res, err := c.waitForResult(ctx, "generate_video", jobID, timeout)
	if err != nil {
		return nil, err
	}
	if res.Status != "completed" {
		return nil, fmt.Errorf("video render failed: %s", res.Message)
	}
	var vr VideoResult
	if err := json.Unmarshal(res.Video, &vr); err != nil {
		return nil, fmt.Errorf("decode video result: %w", err)
	}
	return &vr, nil
}

func (c *Client) waitForResult(ctx context.Context, taskType, jobID string, timeout time.Duration) (*Result, error) {
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, fmt.Errorf("timeout waiting for %s job %s", taskType, jobID)
		}
		res, ok, err := c.GetResult(ctx, jobID)
		if err != nil {
			return nil, err
		}
		if ok {
			return res, nil
		}
		wait := 200 * time.Millisecond
		if remaining < wait {
			wait = remaining
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
}

// GetResult returns the stored result for a job_id, checking the TTL-backed
// key first and falling back to the legacy hash key.
func (c *Client) GetResult(ctx context.Context, jobID string) (*Result, bool, error) {
	raw, err := c.rdb.Get(ctx, resultPrefix+jobID).Result()
	if errors.Is(err, redis.Nil) {
		raw, err = c.rdb.HGet(ctx, resultsKey, jobID).Result()
	}
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, false, nil
		}
		return nil, false, err
	}
	var r Result
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return nil, false, err
	}
	return &r, true, nil
}
