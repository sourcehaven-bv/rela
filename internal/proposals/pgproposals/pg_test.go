package pgproposals_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

// testDBEnv and requireDBEnv mirror the pgstore suite's gate: skip by
// default, but fail when the environment has promised a database.
const (
	testDBEnv    = "RELA_TEST_DATABASE_URL"
	requireDBEnv = "RELA_TEST_DATABASE_REQUIRED"
)

var (
	adminPoolOnce sync.Once
	adminPool     *pgxpool.Pool
	errAdminPool  error
	schemaCounter atomic.Int64
)

func newStore(t *testing.T) proposals.Store {
	t.Helper()
	s, err := pgproposals.New(newScopedPool(t))
	require.NoError(t, err)
	return s
}

func TestConformance(t *testing.T) {
	proposalstest.RunAll(t, newStore)
}

func TestConcurrency(t *testing.T) {
	proposalstest.RunConcurrency(t, newStore)
}

func TestNewRejectsNilHandle(t *testing.T) {
	_, err := pgproposals.New(nil)
	require.Error(t, err)
}

// TestSchemaIsolation proves changesets are scoped per schema, which is what
// makes schema-per-tenant safe.
func TestSchemaIsolation(t *testing.T) {
	ctx := context.Background()
	a := newStore(t)
	b := newStore(t)
	p := proposals.Proposer{Identity: "system:notes", UserKey: "system:notes"}
	_, err := a.Create(ctx, proposalstest.NewChangeset(p, 1), proposalstest.T0)
	require.NoError(t, err)
	_, err = b.Get(ctx, "CS-000001", proposalstest.T0)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	_, err = b.Create(ctx, proposalstest.NewChangeset(p, 1), proposalstest.T0)
	require.NoError(t, err, "the same id in another schema is another changeset")
}

// TestStoreCap_CountsLiveChangesetsOnly fills the store to its cap with rows
// of which one expires first.
func TestStoreCap_CountsLiveChangesetsOnly(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	t0 := proposalstest.T0
	_, err := pool.Exec(ctx, `
		INSERT INTO changesets (id, proposer_identity, source, status, created_at, expires_at, doc, summary)
		SELECT 'CS-F' || lpad(i::text, 6, '0'), 'u-' || i, 's', 'open', $1,
		       CASE WHEN i = 0 THEN $1::timestamptz + interval '1 minute' ELSE $1::timestamptz + interval '1 day' END,
		       '\x7b7d'::bytea, '\x7b7d'::bytea
		FROM generate_series(0, $2 - 1) AS i`, t0, proposals.MaxChangesets)
	require.NoError(t, err)
	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	p := proposals.Proposer{Identity: "alice", UserKey: "alice"}
	_, err = s.Create(ctx, proposalstest.NewChangeset(p, 1), t0)
	require.ErrorIs(t, err, proposals.ErrFull)
	_, err = s.Create(ctx, proposalstest.NewChangeset(p, 1), t0.Add(time.Minute))
	require.NoError(t, err, "an expired changeset does not count toward the cap")
}

// TestCrossProcess runs two pools, standing in for two rela-server
// processes, against one schema: a claim made through one is seen by the
// other.
func TestCrossProcess(t *testing.T) {
	ctx := context.Background()
	pool, dsn := newScopedPoolWithDSN(t)
	a, err := pgproposals.New(pool)
	require.NoError(t, err)
	otherPool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(otherPool.Close)
	b, err := pgproposals.New(otherPool)
	require.NoError(t, err)
	p := proposals.Proposer{Identity: "system:notes", UserKey: "system:notes"}
	cs, err := a.Create(ctx, proposalstest.NewChangeset(p, 1), proposalstest.T0)
	require.NoError(t, err)
	_, err = a.Append(ctx, cs.ID, p, cs.Source, cs.Revision, []proposals.Op{proposalstest.PatchOp("T-1")}, proposalstest.T0)
	require.NoError(t, err)
	_, err = a.Transition(ctx, cs.ID, p, []proposals.Status{proposals.StatusOpen}, proposals.StatusSubmitted,
		proposalstest.T0.Add(time.Hour), proposalstest.T0)
	require.NoError(t, err)
	c := proposals.Claim{Seqs: []int{1}, By: "alice", Token: strings.Repeat("c", 32), Until: proposalstest.T0.Add(time.Minute)}
	_, err = a.ClaimOps(ctx, cs.ID, c, proposalstest.T0)
	require.NoError(t, err)
	c.Token = strings.Repeat("d", 32)
	_, err = b.ClaimOps(ctx, cs.ID, c, proposalstest.T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
}

// TestHighestReserved_UsesIndex: every live create of a sequential type runs
// this query, so it must not read the reserved ids of other prefixes.
func TestHighestReserved_UsesIndex(t *testing.T) {
	ctx := context.Background()
	pool := newScopedPool(t)
	_, err := pool.Exec(ctx, `
		INSERT INTO changesets (id, proposer_identity, source, status, created_at, expires_at, doc, summary)
		VALUES ('CS-1', 'a', 'b', 'open', now(), now() + interval '1 day', '', '')`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `
		INSERT INTO changeset_refs (changeset_id, entity_id, undecided, reserves)
		SELECT 'CS-1', CASE WHEN n % 1000 = 0 THEN 'T-' ELSE 'OTHER-' END || n, true, true
		FROM generate_series(1, 20000) n`)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `ANALYZE changeset_refs`)
	require.NoError(t, err)

	rows, err := pool.Query(ctx, "EXPLAIN "+pgproposals.HighestReservedSQL,
		"T-", time.Now(), pgproposals.MaxIDDigits, "T.")
	require.NoError(t, err)
	plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
	require.NoError(t, err)
	require.Contains(t, strings.Join(plan, "\n"), "changeset_refs_reserved_idx")

	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	got, err := s.HighestReserved(ctx, "t", time.Now())
	require.NoError(t, err)
	require.Equal(t, 20000, got)
}

func newScopedPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, _ := newScopedPoolWithDSN(t)
	return pool
}

func newScopedPoolWithDSN(t *testing.T) (pool *pgxpool.Pool, scopedDSN string) {
	t.Helper()
	admin := adminConn(t)
	ctx := context.Background()
	schema := fmt.Sprintf("relaproposals_%d_%d", os.Getpid(), schemaCounter.Add(1))
	_, err := admin.Exec(ctx, "CREATE SCHEMA "+quoteIdent(schema))
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+quoteIdent(schema)+" CASCADE")
	})
	cfg, err := pgxpool.ParseConfig(os.Getenv(testDBEnv))
	require.NoError(t, err)
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	cfg.MaxConns = 4
	cfg.MinConns = 0
	pool, err = pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	require.NoError(t, pgstore.Migrate(ctx, pool))
	scopedDSN = cfg.ConnString()
	if !strings.Contains(scopedDSN, "search_path") {
		sep := "?"
		if strings.Contains(scopedDSN, "?") {
			sep = "&"
		}
		scopedDSN += sep + "search_path=" + schema + ",public"
	}
	return pool, scopedDSN
}

func adminConn(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv(testDBEnv)
	if dsn == "" {
		if v := os.Getenv(requireDBEnv); v != "" && v != "0" && !strings.EqualFold(v, "false") {
			t.Fatalf("%s is set, so the pgproposals suite must run, but %s is empty", requireDBEnv, testDBEnv)
		}
		t.Skipf("%s not set; skipping pgproposals integration tests", testDBEnv)
	}
	adminPoolOnce.Do(func() {
		adminPool, errAdminPool = pgxpool.New(context.Background(), dsn)
	})
	require.NoError(t, errAdminPool)
	return adminPool
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// TestEraseEntity_AtRest reads the document, the summary and the index rows.
func TestEraseEntity_AtRest(t *testing.T) {
	pool := newScopedPool(t)
	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	proposalstest.RunErasedAtRest(t, s, func() string {
		var raw string
		require.NoError(t, pool.QueryRow(context.Background(), `
			SELECT string_agg(convert_from(doc, 'UTF8') || convert_from(summary, 'UTF8'), ' ')
			       || (SELECT string_agg(entity_id, ' ') FROM changeset_refs)
			FROM changesets`).Scan(&raw))
		return raw
	})
}
