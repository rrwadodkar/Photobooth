-- 008: Auto-generated memory highlight videos.
CREATE TABLE IF NOT EXISTS memory_videos (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title TEXT NOT NULL,
    subtitle TEXT NOT NULL DEFAULT '',
    theme TEXT NOT NULL DEFAULT 'warm',
    source_type TEXT NOT NULL DEFAULT 'auto',
    source_id TEXT NOT NULL DEFAULT '',
    photo_ids UUID[] NOT NULL DEFAULT '{}',
    cover_photo_id UUID,
    duration_seconds DOUBLE PRECISION NOT NULL DEFAULT 0,
    video_path TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'queued',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_memory_videos_user ON memory_videos(user_id, created_at DESC);
