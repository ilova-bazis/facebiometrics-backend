ALTER TABLE embeddings
    ADD COLUMN model TEXT,
    ADD COLUMN model_pack TEXT,
    ADD COLUMN detector TEXT,
    ADD COLUMN embedder TEXT,
    ADD COLUMN insightface_version TEXT,
    ADD COLUMN norm TEXT;
