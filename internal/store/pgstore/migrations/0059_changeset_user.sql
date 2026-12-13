-- pgstore schema, version 59: the user behind a changeset (TKT-VZWBK1G).
--
-- proposer_identity is a hash of the user, the client and its scopes, so it
-- does not find everything one person proposed. proposer_user is a key of the
-- user and the organization alone. An erasure of a person deletes by it, and
-- the cap per user counts on it. A row from before this version has an empty
-- key, which no erasure and no cap matches; it goes when it expires.

ALTER TABLE changesets ADD COLUMN IF NOT EXISTS proposer_user TEXT COLLATE "C" NOT NULL DEFAULT '';

-- Serves the erasure of a person.
CREATE INDEX IF NOT EXISTS changesets_proposer_user_idx ON changesets (proposer_user);
