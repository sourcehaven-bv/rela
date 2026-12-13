package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestReadsView pins that a read uses the open transaction only on a ctx that
// asks for it.
func TestReadsView(t *testing.T) {
	ctx := context.Background()
	outer, inner := memstore.New(), memstore.New()
	key := entity.RelationKey{From: "A-1", Type: "links", To: "A-2"}
	for _, st := range []store.Store{outer, inner} {
		for _, id := range []string{"A-1", "A-2"} {
			require.NoError(t, st.CreateEntity(ctx, &entity.Entity{ID: id, Type: "a"}))
		}
	}
	_, err := inner.CreateRelation(ctx, key, nil)
	require.NoError(t, err)
	reads := store.ReadsView(outer)
	inTx := store.ContextWithTxView(ctx, inner)

	for name, tc := range map[string]struct {
		ctx  context.Context //nolint:containedctx // a test case
		want bool
	}{
		"no transaction":          {store.ContextReadsView(ctx), false},
		"transaction, not marked": {inTx, false},
		"transaction, marked":     {store.ContextReadsView(inTx), true},
		"mark undone":             {store.ContextReadsOuter(store.ContextReadsView(inTx)), false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := reads.GetRelation(tc.ctx, key)
			assert.Equal(t, tc.want, err == nil)
			if !tc.want {
				require.ErrorIs(t, err, store.ErrNotFound)
			}
			found := 0
			for _, err := range reads.ListRelations(tc.ctx, store.RelationQuery{From: "A-1"}) {
				require.NoError(t, err)
				found++
			}
			assert.Equal(t, tc.want, found == 1)
		})
	}
	assert.Nil(t, store.ReadsView(nil))
}
