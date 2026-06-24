ALTER TABLE source_images
    ADD COLUMN IF NOT EXISTS content_hash TEXT,
    ADD COLUMN IF NOT EXISTS ingest_source TEXT NOT NULL DEFAULT 'browser_upload',
    ADD COLUMN IF NOT EXISTS original_available BOOLEAN NOT NULL DEFAULT TRUE;

CREATE UNIQUE INDEX IF NOT EXISTS idx_source_images_content_hash
    ON source_images(content_hash)
    WHERE content_hash IS NOT NULL;
