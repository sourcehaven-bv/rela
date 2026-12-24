-- 0064_sequence_counters.sql: the last number each sequence property gave out
-- (TKT-YGCBXGR).
--
-- One row per entity type, property and period. A create advances it in its
-- own transaction, which holds the write advisory lock, so a failed create
-- leaves no gap. A row stays when its entities are deleted: the number of a
-- deleted entity must not return.

CREATE TABLE IF NOT EXISTS sequence_counters (
	type     TEXT COLLATE "C" NOT NULL,
	property TEXT COLLATE "C" NOT NULL,
	period   TEXT COLLATE "C" NOT NULL,
	last     BIGINT NOT NULL,
	PRIMARY KEY (type, property, period)
);
