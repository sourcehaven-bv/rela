package sqlitedb_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

// TestMigrate_v44ToV45CreatedAt pins the backfill of created_at: the oldest
// version since the row was last deleted, or else the last write.
func TestMigrate_v44ToV45CreatedAt(t *testing.T) {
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
	exec(`ALTER TABLE entities DROP COLUMN created_at`)
	exec(`ALTER TABLE marked_entities DROP COLUMN created_at`)
	exec(`PRAGMA user_version = 44`)
	const day = "2026-01-0"
	const midnight = "T00:00:00.000000000Z"
	for _, id := range []string{"KEPT", "REUSED", "PLAIN"} {
		exec(`INSERT INTO entities (id, type, updated_at) VALUES (?, 'feature', ?)`, id, day+"9"+midnight)
	}
	exec(`INSERT INTO marked_entities (id, type, updated_at, deleted_at) VALUES ('MARKED', 'feature', ?, ?)`,
		day+"8"+midnight, day+"9"+midnight)
	for i, v := range []struct{ id, op, at string }{
		{"KEPT", "create", "1"}, {"KEPT", "update", "5"},
		{"REUSED", "create", "1"}, {"REUSED", "delete", "3"}, {"REUSED", "create", "4"},
		{"MARKED", "create", "2"},
	} {
		exec(`INSERT INTO entity_versions (entity_id, vseq, op, type, created_at, content_hash, schema_hash,
			principal_user, principal_tool, triggered_by) VALUES (?, ?, ?, 'feature', ?, '', '', '', '', '')`,
			v.id, i+1, v.op, day+v.at+midnight)
	}
	require.NoError(t, raw.Close())

	db, err = sqlitedb.Open(context.Background(), sqlitedb.Options{Path: path})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	raw, err = sql.Open("sqlite", path)
	require.NoError(t, err)
	for id, want := range map[string]string{"KEPT": "1", "REUSED": "4", "PLAIN": "9", "MARKED": "2"} {
		var got string
		require.NoError(t, raw.QueryRow(`SELECT created_at FROM entities WHERE id = ?1
			UNION ALL SELECT created_at FROM marked_entities WHERE id = ?1`, id).Scan(&got))
		require.Equal(t, day+want+midnight, got, id)
	}
}
