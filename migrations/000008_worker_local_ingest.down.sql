DROP INDEX IF EXISTS idx_source_images_content_hash;

ALTER TABLE source_images
    DROP COLUMN IF EXISTS original_available,
    DROP COLUMN IF EXISTS ingest_source,
    DROP COLUMN IF EXISTS content_hash;
