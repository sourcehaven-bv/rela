package pgstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/pgstore"
)

func TestCaptureSnapshot(t *testing.T) {
	pool := newScopedPool(t)
	s, openErr := pgstore.New(pool)
	require.NoError(t, openErr)
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	e := mkEntity("PAGE-1", "first")
	p := stubProvider{hash: "schema-abc", json: []byte(`{"entities":{},"types":{}}`)}
	capture := func(view store.Store) error {
		if err := view.CreateEntity(ctx, e); err != nil {
			return err
		}
		n, err := view.(*pgstore.Store).CaptureSnapshot(ctx, store.SnapshotRequest{Target: e.Ref(), Projection: p})
		if err == nil {
			require.Equal(t, 1, n)
		}
		return err
	}
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, hashtext(current_schema()))", 0x52454c56)
	require.NoError(t, err)
	require.ErrorIs(t, s.Tx(ctx, capture), store.ErrConflict)
	require.NoError(t, tx.Rollback(ctx))
	abort := errors.New("abort")
	require.ErrorIs(t, s.Tx(ctx, func(view store.Store) error {
		if captureErr := capture(view); captureErr != nil {
			return captureErr
		}
		return abort
	}), abort)
	rows, err := s.VersionStore().ListVersions(ctx, e.Ref())
	require.NoError(t, err)
	require.Empty(t, rows)
	require.NoError(t, s.Tx(ctx, capture))
	rows, err = s.VersionStore().ListVersions(ctx, e.Ref())
	require.NoError(t, err)
	require.Len(t, rows, 1)
}
