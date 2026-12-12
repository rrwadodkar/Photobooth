-- 007: Per-user local AI inference settings (Ollama, LM Studio, llama.cpp, OpenAI-compatible).
CREATE TABLE IF NOT EXISTS ai_settings (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    provider TEXT NOT NULL DEFAULT 'ollama',
    base_url TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    api_key TEXT NOT NULL DEFAULT '',
    fallback_providers TEXT[] NOT NULL DEFAULT '{}',
    timeout_seconds INT NOT NULL DEFAULT 180,
    max_tokens INT NOT NULL DEFAULT 256,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
