ALTER TABLE face_detections
    DROP COLUMN IF EXISTS crop_path;

ALTER TABLE source_images
    DROP COLUMN IF EXISTS thumbnail_path,
    DROP COLUMN IF EXISTS display_path;
