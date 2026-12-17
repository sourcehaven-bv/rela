package visibility_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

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
	made := map[string][]*entity.Entity{
		"T-2": {{ID: "T-2", Type: "ticket"}},
		"P-1": {{ID: "P-1", Type: "page", Face: "draft"}},
		"P-2": {{ID: "P-2", Type: "page", Face: "draft"}},
	}
	stored := visibility.Unrestricted(st).WithWorld(visibility.WorldOf(store.TrivialScope()))
	rows, err := visibility.WithCreatedRows(stored, func(id string) []*entity.Entity { return made[id] })
	require.NoError(t, err)

	for addr, want := range map[string]string{
		"T-1": "T-1", "T-2": "T-2", "P-1@draft": "P-1@draft", "P-1@published": "P-1@published",
		"P-2@draft": "P-2@draft",
	} {
		ref, targetErr := rows.WriteTarget(ctx, addr)
		require.NoError(t, targetErr, addr)
		assert.Equal(t, want, ref.String())
	}
	for _, addr := range []string{"T-3", "P-2@published", "T-2@draft", "T-2@", ""} {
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
	_, ok, err = rows.Family(ctx, "T-3")
	require.NoError(t, err)
	assert.False(t, ok)

	assert.Equal(t, "ticket", rows.Row("T-2").Type)
	assert.Nil(t, rows.Row("T-1"), "a stored row is not a new one")
	assert.Nil(t, rows.Row("@"), "not an address")
	_, err = visibility.WithCreatedRows(nil, nil)
	require.Error(t, err)
}
