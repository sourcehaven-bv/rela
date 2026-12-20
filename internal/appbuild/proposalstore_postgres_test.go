//go:build postgres

package appbuild_test

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// proposalStoreFor returns the postgres proposal store in the schema of dsn, on a
// pool of its own.
func proposalStoreFor(t *testing.T, dsn string) proposals.Store {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	st, err := pgproposals.New(pool)
	require.NoError(t, err)
	return st
}

const sequenceSchema = `
entities:
  job:
    label: Job
    id_type: sequential
    id_prefix: "JOB-"
    properties:
      title: {type: string, required: true}
relations:
  after: {from: [job], to: [job]}
`

// proposeJob stores a changeset in which the user proposes one job, and
// returns the id it holds.
func proposeJob(t *testing.T, svc *appbuild.Services, user string) string {
	t.Helper()
	ctx := principal.With(context.Background(), principal.Principal{User: user, Tool: principal.ToolMCP})
	p := appbuild.Proposals(svc)
	require.NotNil(t, p)
	s, err := p.Writer.OpenChangeset(ctx, "mcp", "")
	require.NoError(t, err)
	ctx, _ = proposer.WithSession(ctx, s)
	res, err := p.Writer.CreateEntity(ctx,
		&entity.Entity{Type: "job", Properties: map[string]any{"title": "proposed"}}, entity.CreateOptions{})
	require.NoError(t, err)
	return res.Entity.ID
}

func createJob(ctx context.Context, t *testing.T, svc *appbuild.Services) string {
	t.Helper()
	res, err := svc.EntityManager().CreateEntity(ctx,
		&entity.Entity{Type: "job", Properties: map[string]any{"title": "live"}}, entity.CreateOptions{})
	require.NoError(t, err)
	return res.Entity.ID
}

// TestProposals_TenantsKeepTheirOwn pins that two tenants assembled from one
// base see neither the changesets nor the held ids of the other.
func TestProposals_TenantsKeepTheirOwn(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, sequenceSchema)
	base, err := appbuild.DiscoverSharedBase(root, script.NewEngine())
	require.NoError(t, err)
	ctx := context.Background()
	a, err := base.OpenAndAssemble(ctx, backendtest.DSN(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = a.Close() })
	b, err := base.OpenAndAssemble(ctx, backendtest.DSN(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = b.Close() })
	require.NotSame(t, appbuild.ProposalStore(a), appbuild.ProposalStore(b))
	require.NotSame(t, appbuild.ProposalLimiter(a), appbuild.ProposalLimiter(b))

	held := proposeJob(t, a, "alice")
	assert.Equal(t, "JOB-001", held)
	assert.Len(t, allChangesets(t, appbuild.ProposalStore(a)), 1)
	assert.Empty(t, allChangesets(t, appbuild.ProposalStore(b)))

	live := principal.With(ctx, principal.Principal{User: "alice", Tool: "test"})
	assert.Equal(t, "JOB-001", createJob(live, t, b), "the other tenant's held id is free here")
	assert.Equal(t, "JOB-002", createJob(live, t, a), "the held id is skipped")

	require.NoError(t, a.Store().Tx(ctx, func(view store.Store) error {
		n, err := appbuild.HeldIDsOn(ctx, a, view, "JOB-")
		require.NoError(t, err)
		assert.Equal(t, 1, n, "a's own transaction reads a's held ids")
		return nil
	}))
	require.NoError(t, b.Store().Tx(ctx, func(view store.Store) error {
		_, err := appbuild.HeldIDsOn(ctx, a, view, "JOB-")
		assert.ErrorContains(t, err, "another store", "b's transaction may not read a's held ids")
		return nil
	}))
}

// TestProposals_HeldIDsOnTheTransaction pins that a create of generated ids in
// a transaction asks for the held ids on its own connection: with a pool of one
// connection, a second one would never come.
func TestProposals_HeldIDsOnTheTransaction(t *testing.T) {
	root := t.TempDir()
	writeMetamodelBody(t, root, sequenceSchema)
	dsn, err := url.Parse(backendtest.DSN(t))
	require.NoError(t, err)
	q := dsn.Query()
	q.Set("pool_max_conns", "1")
	dsn.RawQuery = q.Encode()
	svc, err := newOnDisk(t, dsn.String(), root)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	assert.Equal(t, "JOB-001", proposeJob(t, svc, "alice"))

	ctx, cancel := context.WithTimeout(
		principal.With(context.Background(), principal.Principal{User: "alice", Tool: "test"}), 20*time.Second)
	defer cancel()
	batch, err := entitymanager.CreateBatch(ctx, svc.EntityManager(), entitymanager.Batch{
		Entities: []entitymanager.BatchEntity{
			{Entity: &entity.Entity{Type: "job", Properties: map[string]any{"title": "one"}}},
			{Entity: &entity.Entity{Type: "job", Properties: map[string]any{"title": "two"}}},
		},
		Relations: []entitymanager.BatchRelation{
			{From: entitymanager.BatchEnd{Index: 1}, Type: "after", To: entitymanager.BatchEnd{Index: 0}},
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "JOB-002", batch.Entities[0].Entity.ID)
	assert.Equal(t, "JOB-003", batch.Entities[1].Entity.ID)

	linked, err := entitymanager.CreateLinked(ctx, svc.EntityManager(), entitymanager.LinkedCreate{
		Entity:     &entity.Entity{Type: "job", Properties: map[string]any{"title": "three"}},
		RelateType: "after", RelateTo: batch.Entities[1].Entity.ID,
	})
	require.NoError(t, err)
	assert.Equal(t, "JOB-004", linked.Create.Entity.ID)
}
