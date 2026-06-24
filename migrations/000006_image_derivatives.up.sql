ALTER TABLE source_images
    ADD COLUMN display_path TEXT,
    ADD COLUMN thumbnail_path TEXT;

ALTER TABLE face_detections
    ADD COLUMN crop_path TEXT;
