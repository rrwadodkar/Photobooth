-- 003: Automatic face detection.
-- person_faces stores enrolled reference embeddings (harvested from manual
-- tags and confirmed one-click assigns) used to auto-identify faces.
-- detected_faces stores per-photo detections (box + embedding + best match)
-- so the UI can show them and support one-click assign without re-running
-- detection. Embeddings are 128-d L2-normalized float32 vectors, stored as
-- float8[] (lib/pq scans/writes these to/from Go []float64 natively).

CREATE TABLE IF NOT EXISTS person_faces (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    person_id UUID NOT NULL REFERENCES people(id) ON DELETE CASCADE,
    embedding double precision[] NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_person_faces_user ON person_faces(user_id);
CREATE INDEX IF NOT EXISTS idx_person_faces_person ON person_faces(person_id);

CREATE TABLE IF NOT EXISTS detected_faces (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    photo_id UUID NOT NULL REFERENCES photos(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    x DOUBLE PRECISION NOT NULL,
    y DOUBLE PRECISION NOT NULL,
    w DOUBLE PRECISION NOT NULL,
    h DOUBLE PRECISION NOT NULL,
    embedding double precision[] NOT NULL,
    -- Best auto-match (NULL when unidentified -> one-click assign in UI).
    person_id UUID REFERENCES people(id) ON DELETE SET NULL,
    score DOUBLE PRECISION,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_detected_faces_photo ON detected_faces(photo_id);
CREATE INDEX IF NOT EXISTS idx_detected_faces_user ON detected_faces(user_id);
