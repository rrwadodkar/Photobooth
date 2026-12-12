-- 004: Scan job tracking.
CREATE TABLE IF NOT EXISTS scan_jobs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    root TEXT NOT NULL,
    active BOOLEAN DEFAULT true,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    seen INT DEFAULT 0,
    indexed INT DEFAULT 0,
    skipped INT DEFAULT 0,
    failed INT DEFAULT 0,
    current_path TEXT,
    current_folder TEXT,
    last_error TEXT,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_scan_jobs_active ON scan_jobs(active);
CREATE INDEX IF NOT EXISTS idx_scan_jobs_user ON scan_jobs(user_id);
