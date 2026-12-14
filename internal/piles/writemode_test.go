package piles_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/piles"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// TestService_ProposalMode pins that a proposing caller reads its piles and
// writes none, not even the declared piles a list creates for a live caller.
func TestService_ProposalMode(t *testing.T) {
	svc := newService(t, piles.Options{Declared: []piles.Declared{{Key: "fav", Name: "Favorites", Icon: "star"}}})
	live := as("alice")
	propose := writemode.With(live, writemode.Propose)

	got, err := svc.List(propose)
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = svc.List(live)
	require.NoError(t, err)
	require.Len(t, got, 1)
	id := got[0].ID

	name := "n"
	refs := []entity.Ref{r("A-1")}
	writes := map[string]func() error{
		"create": func() error { _, e := svc.Create(propose, piles.CreateRequest{Name: name}); return e },
		"update": func() error { _, e := svc.Update(propose, id, &name, nil); return e },
		"delete": func() error { return svc.Delete(propose, id) },
		"add":    func() error { _, e := svc.Add(propose, id, refs); return e },
		"remove": func() error { return svc.Remove(propose, id, refs) },
		"push":   func() error { _, e := svc.Push(propose, piles.PushRequest{Key: "fav", Refs: refs}); return e },
		"read":   func() error { return svc.MarkRead(propose, id, refs, false) },
		"opened": func() error { return svc.MarkOpened(propose, refs) },
	}
	for op, write := range writes {
		var refused *writemode.RefusedError
		require.ErrorAs(t, write(), &refused, op)
	}
	got, err = svc.List(propose)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "Favorites", got[0].Name)
}
