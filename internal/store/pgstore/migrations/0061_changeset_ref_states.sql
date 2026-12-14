-- pgstore schema, version 61: the content state of a changeset ref (TKT-K5NDTA8).
--
-- A changeset copies entity content, so a job looks for copies of entities that
-- are gone. It reads this table and never the changesets. For that it needs the
-- content state each op is on, and which refs are creates of the changeset
-- itself, because those name an entity that does not exist yet.
--
-- An existing row keeps the defaults: it names the whole entity, as it always
-- did, and is not known to be a create. Every hook decides on the changeset
-- itself, so such a row never erases a create. It is rewritten with its
-- changeset. Every statement is idempotent, because a migration test replays the
-- ladder.

ALTER TABLE changeset_refs ADD COLUMN IF NOT EXISTS face TEXT COLLATE "C" NOT NULL DEFAULT '';
ALTER TABLE changeset_refs ADD COLUMN IF NOT EXISTS own BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE changeset_refs DROP CONSTRAINT IF EXISTS changeset_refs_pkey;
ALTER TABLE changeset_refs ADD CONSTRAINT changeset_refs_pkey
    PRIMARY KEY (changeset_id, entity_id, face, own);

-- Serves the job: it pages over the distinct entities and states.
CREATE INDEX IF NOT EXISTS changeset_refs_sweep_idx ON changeset_refs (entity_id, face) WHERE NOT own;
