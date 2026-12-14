package sqlitedb_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

// TestMigrate_v44ToV45IDSince pins the backfill of id_since: the last write,
// or a later rename onto the id, which did not touch updated_at before v45.
// A rename counts by its version and by the id it retired.
func TestMigrate_v44ToV45IDSince(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v44.db")
	db, err := sqlitedb.Open(context.Background(), sqlitedb.Options{Path: path})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		_, execErr := raw.Exec(q, args...)
		require.NoError(t, execErr, q)
	}
	exec(`ALTER TABLE entities DROP COLUMN id_since`)
	exec(`ALTER TABLE marked_entities DROP COLUMN id_since`)
	exec(`PRAGMA user_version = 44`)
	const day = "2026-01-0"
	const midnight = "T00:00:00.000000000Z"
	for id, written := range map[string]string{
		"LIVE": "9", "RENAMED": "3", "EDITED": "9", "RETIRED": "3", "AGAIN": "3",
	} {
		exec(`INSERT INTO entities (id, type, updated_at) VALUES (?, 'feature', ?)`, id, day+written+midnight)
	}
	exec(`INSERT INTO marked_entities (id, type, updated_at, deleted_at) VALUES
		('MARKED', 'feature', ?1, ?2), ('MARKED-RENAMED', 'feature', '2026-01-03T00:00:00.000000000Z', ?2)`,
		day+"8"+midnight, day+"9"+midnight)
	exec(`INSERT INTO entity_versions (entity_id, vseq, op, type, created_at, content_hash, schema_hash,
		principal_user, principal_tool, triggered_by) VALUES ('LIVE', 1, 'create', 'feature', ?, '', '', '', '', '')`,
		day+"1"+midnight)
	for id, at := range map[string]string{"RENAMED": "6", "EDITED": "5", "AGAIN": "5", "MARKED-RENAMED": "6"} {
		exec(`INSERT INTO entity_versions (entity_id, op, prev_id, type, created_at, content_hash, schema_hash,
			principal_user, principal_tool, triggered_by) VALUES (?, 'rename', 'OLD', 'feature', ?, '', '', '', '', '')`,
			id, day+at+midnight)
	}
	for old, r := range map[string][2]string{"OLD-1": {"RETIRED", "4"}, "OLD-2": {"AGAIN", "7"}, "OLD-3": {"AGAIN", "2"}} {
		exec(`INSERT INTO retired_ids (id, successor, retired_at) VALUES (?, ?, ?)`, old, r[0], day+r[1]+midnight)
	}
	require.NoError(t, raw.Close())

	db, err = sqlitedb.Open(context.Background(), sqlitedb.Options{Path: path})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	raw, err = sql.Open("sqlite", path)
	require.NoError(t, err)
	for id, want := range map[string]string{
		"LIVE": "9", "RENAMED": "6", "EDITED": "9", "RETIRED": "4", "AGAIN": "7", "MARKED": "8", "MARKED-RENAMED": "6",
	} {
		var got string
		require.NoError(t, raw.QueryRow(`SELECT id_since FROM entities WHERE id = ?1
			UNION ALL SELECT id_since FROM marked_entities WHERE id = ?1`, id).Scan(&got))
		require.Equal(t, day+want+midnight, got, id)
	}
}
