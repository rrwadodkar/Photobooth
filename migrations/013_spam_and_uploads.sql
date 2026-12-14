-- 013: Smart spam album classification flags and resumable chunked upload sessions.
ALTER TABLE photos
    ADD COLUMN IF NOT EXISTS spam_status TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS spam_reason TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_photos_user_spam
    ON photos (user_id, spam_status)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS upload_sessions (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    album_id UUID NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    filename TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT '',
    total_size BIGINT NOT NULL DEFAULT 0,
    uploaded_bytes BIGINT NOT NULL DEFAULT 0,
    expected_sha256 TEXT NOT NULL DEFAULT '',
    temp_path TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'uploading',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_upload_sessions_user
    ON upload_sessions (user_id, created_at DESC);
