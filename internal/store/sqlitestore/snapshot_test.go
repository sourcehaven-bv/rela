package sqlitestore_test

import (
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/sqlitestore"
)

type snapshotProjection struct{}

func (snapshotProjection) Projection() (hash string, data []byte) {
	return "schema-abc", []byte(`{"entities":{},"types":{}}`)
}

func TestCaptureSnapshot(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	e := entity.New("PAGE-1", "page")
	e.SetString("title", "first")
	p := snapshotProjection{}
	capture := func(view store.Store) error {
		if err := view.CreateEntity(ctx, e); err != nil {
			return err
		}
		n, err := view.(*sqlitestore.Store).CaptureSnapshot(ctx, store.SnapshotRequest{Target: e.Ref(), Projection: p})
		if err == nil {
			require.Equal(t, 1, n)
		}
		return err
	}
	abort := errors.New("abort")
	require.ErrorIs(t, s.Tx(ctx, func(view store.Store) error {
		if err := capture(view); err != nil {
			return err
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
