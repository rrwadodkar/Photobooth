-- 005: Add status to photos.
ALTER TABLE photos ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'pending';

-- Create an index on status for faster filtering of pending jobs.
CREATE INDEX IF NOT EXISTS idx_photos_status ON photos(status);
