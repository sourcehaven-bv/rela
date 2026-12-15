package pgproposals_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/pgproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
)

// hookLocks stands in for an entity hook: it locks rows in id order, in one
// transaction, and fails instead of waiting long.
type hookLocks struct {
	tx  pgx.Tx
	pid int
}

func beginHook(t *testing.T, pool *pgxpool.Pool) hookLocks {
	t.Helper()
	tx, err := pool.Begin(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	_, err = tx.Exec(context.Background(), `SET LOCAL lock_timeout = '10s'`)
	require.NoError(t, err)
	h := hookLocks{tx: tx}
	require.NoError(t, tx.QueryRow(context.Background(), `SELECT pg_backend_pid()`).Scan(&h.pid))
	return h
}

func (h hookLocks) lock(id string) error {
	_, err := h.tx.Exec(context.Background(), `SELECT 1 FROM changesets WHERE id = $1 FOR UPDATE`, id)
	return err
}

// waitForBlocked returns once another session waits for a lock that h holds.
func (h hookLocks) waitForBlocked(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	require.Eventually(t, func() bool {
		var n int
		err := pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, h.pid).Scan(&n)
		return err == nil && n > 0
	}, 20*time.Second, 10*time.Millisecond)
}

// twoChangesets stores changeset 1, which lives, and changeset 2, which expires
// an hour after T0. The tuple of changeset 1 is written last.
func twoChangesets(t *testing.T, s proposals.Store) (live, expired proposals.Changeset) {
	t.Helper()
	ctx := context.Background()
	p := proposals.Proposer{Identity: "bot", UserKey: "bot"}
	live, err := s.Create(ctx, proposalstest.NewChangeset(p, 1), proposalstest.T0)
	require.NoError(t, err)
	short := proposalstest.NewChangeset(p, 2)
	short.Expires = proposalstest.T0.Add(time.Hour)
	expired, err = s.Create(ctx, short, proposalstest.T0)
	require.NoError(t, err)
	live, err = s.Append(ctx, live.ID, p, live.Source, live.Revision,
		[]proposals.Op{proposalstest.PatchOp("T-1")}, proposalstest.T0)
	require.NoError(t, err)
	return live, expired
}

// TestLocks_AppendAndHookDoNotDeadlock: a hook holds changeset 1 and then wants
// changeset 2, which has expired. An append to changeset 1 must not hold
// changeset 2 while it waits.
func TestLocks_AppendAndHookDoNotDeadlock(t *testing.T) {
	pool := newScopedPool(t)
	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	live, expired := twoChangesets(t, s)
	hook := beginHook(t, pool)
	require.NoError(t, hook.lock(live.ID))

	done := make(chan error, 1)
	go func() {
		_, err := s.Append(context.Background(), live.ID, live.Proposer, live.Source, live.Revision,
			[]proposals.Op{proposalstest.PatchOp("T-2")}, proposalstest.T0.Add(2*time.Hour))
		done <- err
	}()
	hook.waitForBlocked(t, pool)
	require.NoError(t, hook.lock(expired.ID), "the hook must get the expired changeset")
	require.NoError(t, hook.tx.Commit(context.Background()))
	require.NoError(t, <-done)
}

// TestLocks_PurgeProposerAndHookDoNotDeadlock is the same for a purge of a
// proposer, which locks its rows in id order too.
func TestLocks_PurgeProposerAndHookDoNotDeadlock(t *testing.T) {
	pool := newScopedPool(t)
	s, err := pgproposals.New(pool)
	require.NoError(t, err)
	live, expired := twoChangesets(t, s)
	hook := beginHook(t, pool)
	require.NoError(t, hook.lock(live.ID))

	done := make(chan error, 1)
	go func() {
		_, err := s.PurgeProposer(context.Background(), live.Proposer.UserKey)
		done <- err
	}()
	hook.waitForBlocked(t, pool)
	require.NoError(t, hook.lock(expired.ID), "the hook must get the second changeset")
	require.NoError(t, hook.tx.Commit(context.Background()))
	require.NoError(t, <-done)
}
