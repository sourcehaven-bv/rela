package pgproposals_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
)

// seedRefs stores one open changeset with a patch of T-1 and a create of N-1.
func seedRefs(ctx context.Context, t *testing.T, s proposals.Store) proposals.Changeset {
	t.Helper()
	p := proposals.Proposer{Identity: "system:notes", UserKey: "system:notes"}
	cs, err := s.Create(ctx, proposalstest.NewChangeset(p, 1), proposalstest.T0)
	require.NoError(t, err)
	cs, err = s.Append(ctx, cs.ID, p, cs.Source, cs.Revision,
		[]proposals.Op{proposalstest.PatchOp("T-1"), proposalstest.ChosenIDOp("N-1")}, proposalstest.T0)
	require.NoError(t, err)
	return cs
}

// TestRefStatesMigration_ExistingRows runs migration 0063 over a table that has
// rows of the old shape, twice. Such a row names the whole entity, and a create
// behind it is still not erased.
func TestRefStatesMigration_ExistingRows(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	before := seedRefs(ctx, t, s)
	_, err = pool.Exec(ctx, `
		ALTER TABLE changeset_refs DROP CONSTRAINT changeset_refs_pkey;
		DROP INDEX changeset_refs_sweep_idx;
		ALTER TABLE changeset_refs DROP COLUMN face, DROP COLUMN own;
		ALTER TABLE changeset_refs ADD PRIMARY KEY (changeset_id, entity_id)`)
	require.NoError(t, err)
	ddl, err := os.ReadFile("../../store/pgstore/migrations/0063_changeset_ref_states.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = pool.Exec(ctx, string(ddl))
		require.NoError(t, err)
	}

	refs, err := s.StoredRefs(ctx, entity.Ref{}, 0)
	require.NoError(t, err)
	assert.Equal(t, []entity.Ref{{ID: "N-1"}, {ID: "T-1"}}, refs)
	n, err := s.EraseEntity(ctx, entity.Ref{ID: "N-1"}, proposalstest.T0)
	require.NoError(t, err)
	assert.Zero(t, n, "a create that is not accepted stays")
	got, err := s.Get(ctx, before.ID, proposalstest.T0)
	require.NoError(t, err)
	assert.Equal(t, before, got)
	n, err = s.EraseEntity(ctx, entity.Ref{ID: "T-1"}, proposalstest.T0)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	refs, err = s.StoredRefs(ctx, entity.Ref{}, 0)
	require.NoError(t, err)
	assert.Empty(t, refs, "the changeset was written again, so its create is known as one")
}

// TestStoredRefs_UsesIndex pins that a page of the sweep walks its index from where
// the last page ended, without a sort.
func TestStoredRefs_UsesIndex(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	seedRefs(ctx, t, s)
	_, err = pool.Exec(ctx, `
		INSERT INTO changeset_refs (changeset_id, entity_id, undecided)
		SELECT 'CS-000001', 'F-' || i, true FROM generate_series(1, 5000) AS i`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `ANALYZE changeset_refs`)
	require.NoError(t, err)
	rows, err := pool.Query(ctx, `EXPLAIN `+pgproposals.StoredRefsSQL, "F-1", "", 200)
	require.NoError(t, err)
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	plan := strings.Join(lines, "\n")
	assert.Contains(t, plan, "changeset_refs_sweep_idx")
	assert.NotContains(t, plan, "Sort")
}
