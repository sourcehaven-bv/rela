package entitymanager

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// A unique value no store can hold is not looked up: Postgres fails on it as
// a query argument, and the write would answer as a server fault instead of
// the store's refusal. The nil store panics when it is read.
func TestCheckUniqueProperties_SkipsInvalidText(t *testing.T) {
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{
		"ticket": {Properties: map[string]metamodel.PropertyDef{"code": {Type: "string", Unique: true}}},
	}}
	for _, value := range []string{"a\x00b", "\xc80"} {
		e := &entity.Entity{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"code": value}}
		require.NoError(t, checkUniqueProperties(context.Background(), meta, nil, e, ""))
	}
}
