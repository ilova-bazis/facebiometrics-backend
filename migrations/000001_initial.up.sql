CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS users (
    id TEXT PRIMARY KEY,
    username TEXT UNIQUE NOT NULL,
    password_hash TEXT NOT NULL,
    display_name TEXT NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('admin', 'curator', 'reviewer')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS sessions (
    id UUID PRIMARY KEY,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS people (
    id TEXT PRIMARY KEY,
    display_name TEXT NOT NULL,
    aliases TEXT[] NOT NULL DEFAULT '{}',
    primary_image_url TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_people_display_name ON people(display_name text_pattern_ops);

CREATE TABLE IF NOT EXISTS source_images (
    id TEXT PRIMARY KEY,
    original_filename TEXT NOT NULL,
    stored_path TEXT NOT NULL,
    width INT,
    height INT,
    captured_at TIMESTAMPTZ,
    location TEXT,
    camera TEXT,
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_source_images_original_filename ON source_images(original_filename);

CREATE TABLE IF NOT EXISTS face_detections (
    id TEXT PRIMARY KEY,
    source_image_id TEXT NOT NULL REFERENCES source_images(id) ON DELETE CASCADE,
    bounding_box JSONB NOT NULL,
    image_width INT NOT NULL,
    image_height INT NOT NULL,
    confidence FLOAT,
    quality_score FLOAT,
    pose TEXT CHECK (pose IN ('frontal', 'profile', 'partial', 'unknown')),
    status TEXT NOT NULL DEFAULT 'unreviewed' CHECK (status IN ('unreviewed', 'confirmed', 'rejected', 'unsure', 'bad_crop', 'duplicate')),
    assigned_person_id TEXT REFERENCES people(id) ON DELETE SET NULL,
    locked_by_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    locked_until TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_face_detections_status ON face_detections(status);
CREATE INDEX idx_face_detections_created_at ON face_detections(created_at);
CREATE INDEX idx_face_detections_available ON face_detections(status, created_at, id) WHERE status = 'unreviewed';
CREATE INDEX idx_face_detections_assigned_person ON face_detections(assigned_person_id);
CREATE INDEX idx_face_detections_locked_until ON face_detections(locked_until);

CREATE TABLE IF NOT EXISTS embeddings (
    id TEXT PRIMARY KEY,
    face_id TEXT UNIQUE NOT NULL REFERENCES face_detections(id) ON DELETE CASCADE,
    vector vector(512) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_embeddings_vector ON embeddings USING ivfflat (vector vector_cosine_ops);

CREATE TABLE IF NOT EXISTS decisions (
    id TEXT PRIMARY KEY,
    face_id TEXT NOT NULL REFERENCES face_detections(id) ON DELETE CASCADE,
    actor_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    action TEXT NOT NULL CHECK (action IN ('confirm', 'reject_suggestion', 'assign_person', 'mark_unsure', 'mark_bad_crop', 'mark_duplicate', 'undo')),
    person_id TEXT REFERENCES people(id) ON DELETE SET NULL,
    undo_decision_id TEXT REFERENCES decisions(id) ON DELETE SET NULL,
    note TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_decisions_face_id ON decisions(face_id);

CREATE TABLE IF NOT EXISTS reference_faces (
    id TEXT PRIMARY KEY,
    face_id TEXT UNIQUE NOT NULL REFERENCES face_detections(id) ON DELETE CASCADE,
    person_id TEXT NOT NULL REFERENCES people(id) ON DELETE CASCADE,
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_reference_faces_person_id ON reference_faces(person_id);

-- Partial unique index: only one primary reference per person.
CREATE UNIQUE INDEX idx_reference_faces_primary ON reference_faces(person_id) WHERE is_primary = TRUE;

CREATE TABLE IF NOT EXISTS system_config (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    default_value TEXT NOT NULL,
    description TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
