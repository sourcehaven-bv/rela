-- pgstore schema, version 54: attachment bytes in object storage.
--
-- An attachment row holds its bytes in `bytes` (the default) or names an
-- object in an S3-compatible bucket. An object row has `bytes` NULL and
-- carries the object's SHA-256 and size, which the generated `sha256`
-- column cannot compute without the bytes. The object key is derived from
-- the schema and object_sha256 (see pgstore/blob.go), so the row stores no
-- key.
--
-- Adding nullable columns without a default and dropping NOT NULL change
-- only the catalog: the table is not rewritten. The constraint is NOT VALID
-- because every existing row has bytes and no object columns, which it
-- allows; new and updated rows are checked. Dropping it first keeps the
-- file safe to run twice.
--
-- A binary older than this migration still writes valid rows (bytes set,
-- object columns NULL). It reads an object row as empty bytes, so enable
-- object storage only once every process runs a binary that has this
-- migration.

ALTER TABLE attachments
    ALTER COLUMN bytes DROP NOT NULL,
    ADD COLUMN IF NOT EXISTS object_sha256 TEXT,
    ADD COLUMN IF NOT EXISTS object_size BIGINT;

ALTER TABLE attachments
    DROP CONSTRAINT IF EXISTS attachments_bytes_or_object,
    ADD CONSTRAINT attachments_bytes_or_object CHECK (
        (bytes IS NULL) = (object_sha256 IS NOT NULL)
        AND (bytes IS NULL) = (object_size IS NOT NULL)
        AND (object_sha256 IS NULL OR object_sha256 ~ '^[0-9a-f]{64}$')
        AND (object_size IS NULL OR object_size >= 0)
    ) NOT VALID;

CREATE INDEX IF NOT EXISTS attachments_object_sha256_idx
    ON attachments (object_sha256) WHERE object_sha256 IS NOT NULL;

-- One random id per schema scopes its object keys, so two databases that
-- share a bucket and prefix never list or collect each other's objects. A
-- dump restored elsewhere keeps the id; see the postgres guide.
CREATE TABLE IF NOT EXISTS attachment_object_scope (
    singleton BOOLEAN PRIMARY KEY DEFAULT true CHECK (singleton),
    id UUID NOT NULL DEFAULT gen_random_uuid()
);
INSERT INTO attachment_object_scope DEFAULT VALUES ON CONFLICT DO NOTHING;
