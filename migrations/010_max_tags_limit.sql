-- 010: Per-user maximum number of tags shown in the Tags view (0..100 slider).
ALTER TABLE ai_settings
    ADD COLUMN IF NOT EXISTS max_tags_limit INT NOT NULL DEFAULT 25;
