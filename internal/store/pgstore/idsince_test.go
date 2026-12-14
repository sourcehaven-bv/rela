package pgstore_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

// TestMigration0057_EntityIDSince pins the backfill of id_since, on live and
// on soft-deleted rows: the insert time, or the rename onto the id, capped by
// the last write because a rename version is dated after the rename.
func TestMigration0057_EntityIDSince(t *testing.T) {
	pool := newScopedPool(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, q, args...)
		require.NoError(t, err, q)
	}
	exec(`ALTER TABLE entities DROP COLUMN id_since`)
	exec(`UPDATE schema_version SET version = 56`)
	for _, id := range []string{"PLAIN", "RENAMED", "EDITED", "RETIRED", "MARKED", "MARKED-PLAIN", "MARKED-RETIRED"} {
		exec(`INSERT INTO entities (id, type, created_at, updated_at) VALUES ($1, 'feature', '2026-01-01', '2026-01-05')`, id)
	}
	exec(`INSERT INTO schema_versions (hash, projection) VALUES ('h', '{}')`)
	for id, at := range map[string]string{"RENAMED": "2026-01-06", "EDITED": "2026-01-03", "MARKED": "2026-01-06"} {
		exec(`INSERT INTO entity_versions (entity_id, op, prev_id, type, created_at, content_hash, schema_hash,
			principal_user, principal_tool, triggered_by) VALUES ($1, 'rename', 'OLD', 'feature', $2::timestamptz,
			'', 'h', '', '', '')`, id, at)
	}
	exec(`INSERT INTO retired_ids (id, successor, retired_at) VALUES
		('OLD-1', 'RETIRED', '2026-01-04'), ('OLD-2', 'MARKED-RETIRED', '2026-01-04'), ('OLD-3', 'RENAMED', '2026-01-02')`)
	exec(`INSERT INTO marked_entities (id, face, deleted_by, row)
		SELECT id, face, '', to_jsonb(e) FROM entities e WHERE id LIKE 'MARKED%'`)
	exec(`DELETE FROM entities WHERE id LIKE 'MARKED%'`)

	require.NoError(t, pgstore.Migrate(ctx, pool))
	for id, want := range map[string]string{
		"PLAIN": "2026-01-01", "RENAMED": "2026-01-05", "EDITED": "2026-01-03",
		"RETIRED": "2026-01-04", "MARKED": "2026-01-05", "MARKED-PLAIN": "2026-01-01", "MARKED-RETIRED": "2026-01-04",
	} {
		var ok bool
		require.NoError(t, pool.QueryRow(ctx, `SELECT since = $2::timestamptz FROM (
			SELECT id, id_since AS since FROM entities
			UNION ALL SELECT id, (row ->> 'id_since')::timestamptz FROM marked_entities) r WHERE id = $1`,
			id, want).Scan(&ok))
		require.True(t, ok, id)
	}
}
