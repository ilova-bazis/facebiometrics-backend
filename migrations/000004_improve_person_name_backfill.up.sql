WITH name_parts AS (
    SELECT
        id,
        regexp_split_to_array(BTRIM(display_name), '\s+') AS parts
    FROM people
    WHERE last_name = ''
      AND first_name = display_name
)
UPDATE people p
SET first_name = COALESCE(NULLIF(name_parts.parts[1], ''), p.display_name),
    last_name = COALESCE(name_parts.parts[2], '')
FROM name_parts
WHERE p.id = name_parts.id;
