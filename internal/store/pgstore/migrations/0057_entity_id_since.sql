-- pgstore schema, version 57: since when a row has held its id (BUG-FMNA8LT).
--
-- A point-in-time read serves a row as it was, and gates it with today's
-- relations of its id. id_since tells whether the row that holds the id today
-- is the one that was served: an insert and a rename set it, an update and an
-- undone delete keep it. NULL means not known, which such a read refuses.
--
-- The backfill takes the insert time, or a later rename onto the id. Every
-- statement is idempotent, because a migration test replays the ladder.

ALTER TABLE entities ADD COLUMN IF NOT EXISTS id_since TIMESTAMPTZ;

UPDATE entities e
SET id_since = GREATEST(e.created_at, (
    SELECT max(v.created_at) FROM entity_versions v WHERE v.entity_id = e.id AND v.op = 'rename'))
WHERE e.id_since IS NULL;

ALTER TABLE entities ALTER COLUMN id_since SET DEFAULT now();
