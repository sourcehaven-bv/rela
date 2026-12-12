package store_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// TestEntityRows pins the row a per-entity validation judges (BUG-8KDJRFP):
// the world's prime, the fallback's prime for an entity the world excludes,
// the implicit row of a type no scope names, every row of an entity neither
// scope resolves, and an aliased type resolved through canonical.
func TestEntityRows(t *testing.T) {
	t.Parallel()
	world := store.NewWorldScope(map[string]store.TypeResolution{
		"policy": {Chain: []entity.Face{"published"}, Fallback: store.FallbackExclude},
	})
	families := store.NewWorldScope(map[string]store.TypeResolution{
		"policy": {Chain: []entity.Face{"draft", "review", "published"}, Fallback: store.FallbackExclude},
	})
	row := func(id, typ string, face entity.Face) *entity.Entity {
		return &entity.Entity{ID: id, Type: typ, Face: face}
	}
	rows := []*entity.Entity{
		row("POL-1", "policy", "draft"),
		row("POL-1", "policy", "published"),
		row("POL-2", "policy", "review"),
		row("POL-2", "policy", "draft"),
		row("TKT-1", "ticket", ""),
		row("POL-3", "policy", ""),
		row("POL-4", "pol", "draft"),
		row("POL-4", "pol", "published"),
	}
	canonical := func(typ string) string {
		if typ == "pol" {
			return "policy"
		}
		return typ
	}

	refs := func(rows []*entity.Entity) []string {
		var out []string
		for _, e := range rows {
			out = append(out, e.Ref().String())
		}
		return out
	}

	assert.Equal(t,
		[]string{"POL-1@published", "POL-2@draft", "TKT-1", "POL-3", "POL-4@published"},
		refs(store.EntityRows(world, families, canonical, rows)))
	assert.Equal(t,
		[]string{"POL-1@published", "POL-2@draft", "TKT-1", "POL-3", "POL-4@draft", "POL-4@published"},
		refs(store.EntityRows(world, families, nil, rows)), "without canonical the alias resolves in no scope")
	assert.Empty(t, store.EntityRows(world, families, nil, nil))
}
