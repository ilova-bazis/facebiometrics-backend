DROP INDEX IF EXISTS idx_people_last_name;
DROP INDEX IF EXISTS idx_people_first_name;
DROP INDEX IF EXISTS idx_people_external_id;

ALTER TABLE people
    DROP COLUMN IF EXISTS notes,
    DROP COLUMN IF EXISTS external_id,
    DROP COLUMN IF EXISTS last_name,
    DROP COLUMN IF EXISTS middle_name,
    DROP COLUMN IF EXISTS first_name;
