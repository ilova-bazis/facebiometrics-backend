ALTER TABLE people
    ADD COLUMN first_name TEXT,
    ADD COLUMN middle_name TEXT,
    ADD COLUMN last_name TEXT,
    ADD COLUMN external_id TEXT,
    ADD COLUMN notes TEXT;

WITH name_parts AS (
    SELECT
        id,
        regexp_split_to_array(BTRIM(display_name), '\s+') AS parts
    FROM people
    WHERE first_name IS NULL
)
UPDATE people p
SET first_name = COALESCE(NULLIF(name_parts.parts[1], ''), p.display_name),
    last_name = COALESCE(name_parts.parts[2], '')
FROM name_parts
WHERE p.id = name_parts.id;

ALTER TABLE people
    ALTER COLUMN first_name SET NOT NULL,
    ALTER COLUMN last_name SET NOT NULL;

CREATE UNIQUE INDEX idx_people_external_id ON people(external_id) WHERE external_id IS NOT NULL;
CREATE INDEX idx_people_first_name ON people(first_name text_pattern_ops);
CREATE INDEX idx_people_last_name ON people(last_name text_pattern_ops);
