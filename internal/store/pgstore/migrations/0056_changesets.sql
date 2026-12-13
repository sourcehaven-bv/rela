-- pgstore schema, version 56: changesets for proposal mode (TKT-0X9UBBP).
--
-- Backs internal/proposals/pgproposals. A changeset is a set of writes an
-- automated writer proposed instead of making, kept until a reviewer accepts
-- or rejects them (DEC-IVGE7QW). Rows live in the tenant's schema like every
-- other table here, so a schema-per-tenant deployment scopes changesets and a
-- tenant erasure drops them with the schema.
--
-- # Not graph content
--
-- No foreign key to entities: a create op names an id that does not exist
-- yet, and the hooks that follow a rename, delete or history purge are the
-- store's own (RenameEntity, MarkStale, PurgeEntity).
--
-- Ids are matched byte-exactly, hence COLLATE "C" as on entities.id. Every
-- statement is idempotent, because a migration test replays the ladder.

CREATE TABLE IF NOT EXISTS changesets (
    id                TEXT        COLLATE "C" PRIMARY KEY,
    proposer_identity TEXT        COLLATE "C" NOT NULL,
    source            TEXT        COLLATE "C" NOT NULL,
    status            TEXT        NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL,
    expires_at        TIMESTAMPTZ NOT NULL,
    -- The whole changeset, ops included, as internal/proposals encodes it
    -- to JSON. Bytes rather than JSONB, so a proposed value comes back
    -- exactly as it was written. The columns above repeat what the queries
    -- filter and order on.
    doc               BYTEA       NOT NULL,
    -- The changeset with each op reduced to its seq, kind and state, so a
    -- list page never reads op values or bodies.
    summary           BYTEA       NOT NULL
);

-- Serves List: newest first, keyset paged on (created_at, id).
CREATE INDEX IF NOT EXISTS changesets_order_idx ON changesets (created_at DESC, id DESC);

-- Serves the per-proposer, per-source cap on open and submitted changesets.
CREATE INDEX IF NOT EXISTS changesets_proposer_idx ON changesets (proposer_identity, source);

-- Serves the prune of expired changesets.
CREATE INDEX IF NOT EXISTS changesets_expires_idx ON changesets (expires_at);

-- Every entity id a changeset's ops reference, and whether an undecided op
-- references it. Rewritten with the changeset on every write.
CREATE TABLE IF NOT EXISTS changeset_refs (
    changeset_id TEXT    COLLATE "C" NOT NULL REFERENCES changesets (id) ON DELETE CASCADE,
    entity_id    TEXT    COLLATE "C" NOT NULL,
    undecided    BOOLEAN NOT NULL,
    PRIMARY KEY (changeset_id, entity_id)
);

-- Serves the entity filter of List and the rename, delete and purge hooks.
CREATE INDEX IF NOT EXISTS changeset_refs_entity_idx ON changeset_refs (entity_id);

-- One row that every Create locks first, so the per-source and store-wide
-- caps see a serialized view and every Create takes the same lock first.
CREATE TABLE IF NOT EXISTS changeset_counters (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    created   BIGINT  NOT NULL DEFAULT 0
);
INSERT INTO changeset_counters DEFAULT VALUES ON CONFLICT DO NOTHING;
