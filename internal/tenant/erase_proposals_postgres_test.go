//go:build postgres

package tenant_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/tenant"
)

// changesetTables returns "schema.table" of each table of the proposals.
func (pv provisioned) changesetTables(t *testing.T) []string {
	t.Helper()
	rows, err := pv.conn.Query(t.Context(),
		"SELECT schemaname || '.' || tablename FROM pg_tables WHERE tablename LIKE 'changeset%' ORDER BY 1")
	require.NoError(t, err)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	return names
}

// TestErase_TakesTheProposals pins that the proposals of a tenant are in the
// tenant's schema, because the erasure of a tenant only drops that schema.
func TestErase_TakesTheProposals(t *testing.T) {
	pv := newProvisioned(t)
	a, err := pv.p.Create(t.Context(), "org-a", tenant.CreateOptions{})
	require.NoError(t, err)
	want := []string{a.Schema + ".changeset_counters", a.Schema + ".changeset_refs", a.Schema + ".changesets"}
	assert.Equal(t, want, pv.changesetTables(t))

	served, err := pv.r.Resolve(t.Context(), "org-a")
	require.NoError(t, err)
	pool, err := pgxpool.New(context.Background(), served.DSN)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	st, err := pgproposals.New(pool)
	require.NoError(t, err)
	who := proposals.Proposer{Identity: "bot", UserKey: "alice"}
	cs, err := st.Create(t.Context(), proposalstest.NewChangeset(who, 1), proposalstest.T0)
	require.NoError(t, err)
	op := proposalstest.PatchOp("N-1")
	op.Values[0].Base = json.RawMessage(`"secret"`)
	_, err = st.Append(t.Context(), cs.ID, who, cs.Source, cs.Revision, []proposals.Op{op}, proposalstest.T0)
	require.NoError(t, err)
	var n int
	err = pv.conn.QueryRow(t.Context(),
		"SELECT count(*) FROM "+pgx.Identifier{a.Schema, "changesets"}.Sanitize()).Scan(&n)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	pool.Close()

	_, _, err = pv.p.Erase(t.Context(), "org-a")
	require.NoError(t, err)
	assert.Empty(t, pv.changesetTables(t))
}
