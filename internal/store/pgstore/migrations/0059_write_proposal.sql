-- 0059_write_proposal.sql: who proposed a write that a reviewer accepted
-- (TKT-OS513VI).
--
-- The value is JSON text (store.Proposal), or NULL for a direct write. TEXT
-- and not JSONB: nothing queries it, and JSONB refuses a NUL character, which
-- would fail the write it only annotates. Old rows read as direct writes.

ALTER TABLE entities          ADD COLUMN IF NOT EXISTS proposal TEXT;
ALTER TABLE relations         ADD COLUMN IF NOT EXISTS proposal TEXT;
ALTER TABLE entity_versions   ADD COLUMN IF NOT EXISTS proposal TEXT;
ALTER TABLE relation_versions ADD COLUMN IF NOT EXISTS proposal TEXT;
