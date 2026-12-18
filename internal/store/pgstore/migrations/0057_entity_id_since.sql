-- pgstore schema, version 57: since when a row has held its id (BUG-FMNA8LT).
--
-- A point-in-time read serves a row as it was, and gates it with today's
-- relations of its id. id_since tells whether the row that holds the id today
-- is the one that was served: an insert and a rename set it, an update and an
-- undone delete keep it. NULL means not known, which such a read refuses.
--
-- The backfill takes the insert time, or a later rename onto the id, from its
-- version or from the id it retired. A rename version is dated after the rename
-- itself, so the last write of the row caps it. A soft-deleted row keeps the column in its saved copy. Every statement
-- is idempotent, because a migration test replays the ladder.

ALTER TABLE entities ADD COLUMN IF NOT EXISTS id_since TIMESTAMPTZ;

UPDATE entities e
SET id_since = GREATEST(e.created_at, (
    SELECT LEAST(max(v.created_at), e.updated_at) FROM entity_versions v
    WHERE v.entity_id = e.id AND v.op = 'rename' HAVING count(*) > 0),
    (SELECT max(r.retired_at) FROM retired_ids r WHERE r.successor = e.id))
WHERE e.id_since IS NULL;

UPDATE marked_entities m
SET row = m.row || jsonb_build_object('id_since', GREATEST((m.row ->> 'created_at')::timestamptz, (
    SELECT LEAST(max(v.created_at), (m.row ->> 'updated_at')::timestamptz) FROM entity_versions v
    WHERE v.entity_id = m.id AND v.op = 'rename' HAVING count(*) > 0),
    (SELECT max(r.retired_at) FROM retired_ids r WHERE r.successor = m.id)))
WHERE m.row ->> 'id_since' IS NULL;

ALTER TABLE entities ALTER COLUMN id_since SET DEFAULT now();
