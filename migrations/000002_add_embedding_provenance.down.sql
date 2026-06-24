ALTER TABLE embeddings
    DROP COLUMN IF EXISTS norm,
    DROP COLUMN IF EXISTS insightface_version,
    DROP COLUMN IF EXISTS embedder,
    DROP COLUMN IF EXISTS detector,
    DROP COLUMN IF EXISTS model_pack,
    DROP COLUMN IF EXISTS model;
