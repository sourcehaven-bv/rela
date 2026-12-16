-- 0060_audit_values.sql: the old and new values of the properties an
-- update_entity audit record names (TKT-60J7BMC).
--
-- One row per audit_log row that has values; doc is a JSON array of
-- audit.FieldChange. Not part of the hash chain: the values are a display
-- aid for the gated change list, not evidence, and can be erased without
-- breaking the chain. A prune deletes them with their rows.

CREATE TABLE IF NOT EXISTS audit_values (
	seq BIGINT NOT NULL PRIMARY KEY,
	doc TEXT NOT NULL
);
