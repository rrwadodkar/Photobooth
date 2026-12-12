-- 009: Per-user mounted library folder path preference.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS library_folder TEXT NOT NULL DEFAULT '';
