package sqlitedb_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
)

// TestMigrateToProposalColumns pins that a v44 database gains the proposal
// column on every table that carries a write or a version, and that running
// the step again is harmless (TKT-OS513VI).
func TestMigrateToProposalColumns(t *testing.T) {
	tables := []string{
		"entities", "relations", "marked_entities", "marked_relations", "entity_versions", "relation_versions",
	}
	path := filepath.Join(t.TempDir(), "v44.db")
	db, err := sqlitedb.Open(context.Background(), sqlitedb.Options{Path: path})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	defer func() { _ = raw.Close() }()
	for _, table := range tables {
		_, err = raw.Exec("ALTER TABLE " + table + " DROP COLUMN proposal")
		require.NoError(t, err, table)
	}
	_, err = raw.Exec(`INSERT INTO entities (id, type, updated_at)
		VALUES ('FEAT-1', 'feature', '2026-01-01T00:00:00.000000000Z')`)
	require.NoError(t, err)

	for i := range 2 {
		_, err = raw.Exec(`PRAGMA user_version = 44`)
		require.NoError(t, err)
		db, err := sqlitedb.Open(context.Background(), sqlitedb.Options{Path: path})
		require.NoErrorf(t, err, "open %d", i)
		require.NoError(t, db.Close())
	}

	for _, table := range tables {
		var n int
		require.NoError(t, raw.QueryRow("SELECT count(proposal) FROM "+table).Scan(&n), table)
		require.Zero(t, n, "%s: an existing row reads as a direct write", table)
	}
}
