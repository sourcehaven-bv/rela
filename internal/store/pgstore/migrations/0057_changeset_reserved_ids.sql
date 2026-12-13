-- pgstore schema, version 57: ids reserved by proposed creates (TKT-DIQO7D9).
--
-- A proposed create holds the id rela generated for it until a reviewer
-- decides. Generation of sequential ids skips those ids, so a later generated id
-- does not take one. The column is true for the generated id of an undecided
-- create op in an open or submitted changeset; pgproposals rewrites it with the changeset. Whether the changeset
-- has expired is read from changesets.expires_at.

ALTER TABLE changeset_refs ADD COLUMN IF NOT EXISTS reserves BOOLEAN NOT NULL DEFAULT FALSE;

-- Serves the highest reserved number of an id prefix, and the check that no
-- two proposals hold one generated id. Holds only reserved ids, so it stays small.
CREATE INDEX IF NOT EXISTS changeset_refs_reserved_idx ON changeset_refs (lower(entity_id)) WHERE reserves;
