package affordances_test

import (
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

const rowRefsPolicy = `
roles:
  cook:
    read: [recipe, ingredient]
  guest:
    read: [recipe]
assignments:
  alice: cook
  bob: guest
`

func rowRefsMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"recipe": {Properties: map[string]metamodel.PropertyDef{
				"name": {Type: metamodel.PropertyTypeString},
				"lines": {Type: metamodel.PropertyTypeRows, Rows: &metamodel.RowsDef{
					Max:    5,
					Fields: map[string]metamodel.PropertyDef{"item": {Type: metamodel.PropertyTypeString}},
					Refs:   map[string]string{"item": "uses"},
				}},
			}},
			"ingredient": {Properties: map[string]metamodel.PropertyDef{"name": {Type: metamodel.PropertyTypeString}}},
		},
		Relations: map[string]metamodel.RelationDef{
			"uses": {From: []string{"recipe"}, To: []string{"ingredient"}},
		},
	}
}

// TestRowRefs_HiddenTargetHidesTheValue: a reader who cannot read a
// referenced entity does not see the rows value, primed or not, and search
// never shows it.
func TestRowRefs_HiddenTargetHidesTheValue(t *testing.T) {
	t.Parallel()
	r, err := affordances.New(rowRefsMeta(), newStubLookup(), declFor(t, policyFromYAML(t, rowRefsPolicy)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := &entity.Entity{ID: "REC-1", Type: "recipe", Properties: map[string]any{
		"name": "soup", "lines": []any{map[string]any{"item": "ING-1"}},
	}}
	empty := &entity.Entity{ID: "REC-2", Type: "recipe", Properties: map[string]any{"lines": []any{}}}
	for _, tc := range []struct {
		user   string
		primed bool
		hidden bool
	}{
		{"alice", false, false}, {"alice", true, false},
		{"bob", false, true}, {"bob", true, true},
	} {
		ctx := ctxFor(t, r, tc.user)
		if tc.primed {
			ctx = r.PrimeTraversals(ctx, []*entity.Entity{rec, empty})
		}
		v := r.FieldVerdicts(ctx, rec)
		if got := v.Visible["lines"] == false && len(v.Visible) > 0; got != tc.hidden {
			t.Errorf("%s primed=%v: lines hidden = %v, want %v (%v)", tc.user, tc.primed, got, tc.hidden, v.Visible)
		}
		if visible, set := v.Visible["name"]; set && !visible {
			t.Errorf("%s: name hidden", tc.user)
		}
		if ev := r.FieldVerdicts(ctx, empty); ev.Visible["lines"] == false && len(ev.Visible) > 0 {
			t.Errorf("%s: an empty rows value is hidden", tc.user)
		}
		scope, err := r.SearchFieldScope(ctx, "recipe")
		if err != nil || !scope.Gates("lines") {
			t.Errorf("%s: search scope %+v, %v does not gate lines", tc.user, scope, err)
		}
	}
}
