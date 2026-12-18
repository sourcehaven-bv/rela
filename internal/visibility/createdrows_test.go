package visibility_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// newRows are rows by entity id.
type newRows struct{ created, faces map[string][]*entity.Entity }

func (r newRows) Created(id string) []*entity.Entity { return r.created[id] }

func (r newRows) CreatedFaces(id string) []*entity.Entity { return r.faces[id] }

// TestCreatedRows: P-9 is an entity that the caller cannot read, and to which it
// adds a face.
func TestCreatedRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "T-1", Type: "ticket"},
		{ID: "P-1", Type: "page", Face: "published"},
	} {
		require.NoError(t, st.CreateEntity(ctx, e))
	}
	made := newRows{
		created: map[string][]*entity.Entity{
			"T-2": {{ID: "T-2", Type: "ticket"}},
			"P-2": {{ID: "P-2", Type: "page", Face: "draft"}},
		},
		faces: map[string][]*entity.Entity{
			"P-1": {{ID: "P-1", Type: "page", Face: "draft"}},
			"P-9": {{ID: "P-9", Type: "page", Face: "draft"}},
		},
	}
	stored := visibility.Unrestricted(st).WithWorld(visibility.WorldOf(store.TrivialScope()))
	rows, err := visibility.WithCreatedRows(stored, made)
	require.NoError(t, err)

	for addr, want := range map[string]string{
		"T-1": "T-1", "T-2": "T-2", "P-1@draft": "P-1@draft", "P-1@published": "P-1@published",
		"P-2@draft": "P-2@draft",
	} {
		ref, targetErr := rows.WriteTarget(ctx, addr)
		require.NoError(t, targetErr, addr)
		assert.Equal(t, want, ref.String())
	}
	for _, addr := range []string{"T-3", "P-2@published", "T-2@draft", "T-2@", "", "P-9", "P-9@draft"} {
		_, targetErr := rows.WriteTarget(ctx, addr)
		require.Error(t, targetErr, addr)
	}
	_, err = rows.WriteTarget(ctx, "T-3")
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = rows.WriteTarget(ctx, "P-1")
	var amb *visibility.AmbiguousAddressError
	require.ErrorAs(t, err, &amb)
	assert.Equal(t, []entity.Face{"published", "draft"}, amb.Faces)

	fam, ok, err := rows.Family(ctx, "T-2")
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, "ticket", fam.Type)
	for _, id := range []string{"T-3", "P-9"} {
		_, ok, err = rows.Family(ctx, id)
		require.NoError(t, err)
		assert.False(t, ok)
	}

	for addr, want := range map[string]bool{
		"T-2": true, "P-1@draft": true, "T-1": false, "@": false, "P-9@draft": false, "P-1@published": false,
	} {
		row, rowErr := rows.Row(ctx, addr)
		require.NoError(t, rowErr)
		assert.Equal(t, want, row != nil, addr)
	}
	_, err = visibility.WithCreatedRows(nil, nil)
	require.Error(t, err)
}

// failingLookup fails every answer about the stored rows.
type failingLookup struct{ visibility.WriteLookup }

func (failingLookup) Family(context.Context, string) (visibility.Family, bool, error) {
	return visibility.Family{}, false, errors.New("asked the store")
}

// TestCreatedRows_RowAsksOnlyForNewOnes: without a new row there is nothing that
// the stored ones decide about.
func TestCreatedRows_RowAsksOnlyForNewOnes(t *testing.T) {
	t.Parallel()
	made := newRows{faces: map[string][]*entity.Entity{"P-1": {{ID: "P-1", Type: "page", Face: "draft"}}}}
	rows, err := visibility.WithCreatedRows(failingLookup{}, made)
	require.NoError(t, err)
	row, err := rows.Row(context.Background(), "T-1")
	require.NoError(t, err)
	assert.Nil(t, row)
	_, err = rows.Row(context.Background(), "P-1@draft")
	require.Error(t, err, "a failed read is not the answer that there is none")
}
