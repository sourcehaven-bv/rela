-- pgstore schema, version 55: one object key per upload.
--
-- An object row names its object by object_sha256 and, from this version,
-- object_gen: 32 hex digits chosen at random for each upload. The key is
-- "<scope id>/<schema>/sha256/<object_sha256>.<object_gen>". Rows written
-- before this version keep object_gen NULL and the key without a suffix.
-- A key is written once, so a delete that garbage collection issued for an
-- unreferenced key can never remove an object a later row names (see
-- pgstore/blob.go). A writer reserves its key in
-- attachment_object_reservations before it uploads, so garbage collection
-- never deletes an object whose row is not committed yet.
--
-- Adding a nullable column without a default changes only the catalog. The
-- constraint is NOT VALID because every existing row has object_gen NULL,
-- which it allows; new and updated rows are checked. Nothing validates it
-- later; there is no row it could reject. Dropping it first
-- keeps the file safe to run twice.
--
-- A binary older than this version does not know object_gen. When it moves
-- a row to other bytes it leaves object_gen as it was, which would name a
-- key that does not exist; the trigger below clears object_gen whenever
-- object_sha256 changes and object_gen does not, so the row names the key
-- without a suffix that the older binary wrote. Such a binary reads a row
-- with object_gen set through the key without a suffix, which usually does
-- not exist, so its reads of new uploads fail until it is replaced. Its
-- garbage collection counts the new keys as foreign and leaves them alone.
-- Its writer still reuses keys without a suffix, so until it is gone a late
-- delete can remove an object it reused, as before this version.

ALTER TABLE attachments
    ADD COLUMN IF NOT EXISTS object_gen TEXT;

ALTER TABLE attachments
    DROP CONSTRAINT IF EXISTS attachments_object_gen,
    ADD CONSTRAINT attachments_object_gen CHECK (
        object_gen IS NULL
        OR (object_sha256 IS NOT NULL AND object_gen ~ '^[0-9a-f]{32}$')
    ) NOT VALID;

CREATE OR REPLACE FUNCTION rela_clear_object_gen() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.object_gen := NULL;
    RETURN NEW;
END
$$;

DROP TRIGGER IF EXISTS attachments_clear_object_gen ON attachments;
CREATE TRIGGER attachments_clear_object_gen
    BEFORE UPDATE ON attachments
    FOR EACH ROW
    WHEN (OLD.object_sha256 IS DISTINCT FROM NEW.object_sha256
          AND OLD.object_gen IS NOT DISTINCT FROM NEW.object_gen)
    EXECUTE FUNCTION rela_clear_object_gen();

CREATE TABLE IF NOT EXISTS attachment_object_reservations (
    object_sha256 TEXT NOT NULL CHECK (object_sha256 ~ '^[0-9a-f]{64}$'),
    object_gen TEXT NOT NULL CHECK (object_gen ~ '^[0-9a-f]{32}$'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (object_sha256, object_gen)
);
