package entitymanager

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestPlanStore_RefusesWrites calls every write of the store that planning
// runs on, the soft delete marks included.
func TestPlanStore_RefusesWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mem := memstore.New()
	e := &entity.Entity{ID: "A-1", Type: "a"}
	require.NoError(t, mem.CreateEntity(ctx, e))
	st := newPlanStore(mem)
	provider, ok := st.(store.SoftDeleteProvider)
	require.True(t, ok, "planning reads the marked ids")
	marks := provider.SoftDelete()
	key := entity.RelationKey{From: "A-1", Type: "r", To: "A-1"}

	writes := map[string]func() error{
		"CreateEntity":   func() error { return st.CreateEntity(ctx, &entity.Entity{ID: "A-2", Type: "a"}) },
		"UpdateEntity":   func() error { return st.UpdateEntity(ctx, e) },
		"UpdateEntityIf": func() error { _, err := st.UpdateEntityIf(ctx, e, store.UpdateCondition{}); return err },
		"DeleteFamily":   func() error { _, err := st.DeleteFamily(ctx, "A-1", true); return err },
		"DeleteFace":     func() error { _, err := st.DeleteFace(ctx, e.Ref()); return err },
		"RenameFamily":   func() error { _, err := st.RenameFamily(ctx, "A-1", "A-2"); return err },
		"CreateRelation": func() error { _, err := st.CreateRelation(ctx, key, nil); return err },
		"UpdateRelation": func() error { _, err := st.UpdateRelation(ctx, key, store.RelationData{}); return err },
		"DeleteRelation": func() error { return st.DeleteRelation(ctx, key) },
		"AttachFile":     func() error { return st.AttachFamilyFile(ctx, "A-1", "p", "f", nil) },
		"DeleteFile":     func() error { return st.DeleteFamilyAttachment(ctx, "A-1", "p", "f") },
		"Tx":             func() error { return st.Tx(ctx, func(store.Store) error { return nil }) },
		"MarkDeleted":    func() error { _, err := marks.MarkDeleted(ctx, "A-1", "x"); return err },
		"Unmark":         func() error { _, err := marks.Unmark(ctx, "A-1"); return err },
		"PurgeMarked":    func() error { _, err := marks.PurgeMarked(ctx, "A-1"); return err },
	}
	for name, write := range writes {
		require.ErrorIs(t, write(), errPlanWrites, name)
	}
	marked, err := marks.ListMarked(ctx)
	require.NoError(t, err)
	assert.Empty(t, marked)
	n, err := mem.CountEntities(ctx, store.EntityQuery{Faces: store.AllFaces()})
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}
