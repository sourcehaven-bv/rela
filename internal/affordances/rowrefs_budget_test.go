package affordances

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// failingBatchMatcher is a face matcher whose batch call always fails.
type failingBatchMatcher struct{ *storetest.Counting }

func (failingBatchMatcher) MatchingFacesBatch(
	context.Context, []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	return nil, errors.New("affordances test: batch failed")
}

// primeFixture seeds n recipes, each referencing one ingredient and one
// tool, of which alice owns every even one. It returns the recipes, the
// metamodel, a counting store, alice's bound ctx and her Request.
func primeFixture(
	t *testing.T, n int, failBatch bool,
) ([]*entity.Entity, *metamodel.Metamodel, *storetest.Counting, context.Context, *acl.Declarative) {
	t.Helper()
	ctx := context.Background()
	base := memstore.New()
	mk := func(id, typ string, props map[string]any) *entity.Entity {
		t.Helper()
		e := &entity.Entity{ID: id, Type: typ, Properties: props}
		if err := base.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	mk("alice", "user", nil)
	var recipes []*entity.Entity
	for i := range n {
		ing, tool := fmt.Sprintf("ING-%03d", i), fmt.Sprintf("TOOL-%03d", i)
		mk(ing, "ingredient", nil)
		mk(tool, "tool", nil)
		if i%2 == 0 {
			for _, id := range []string{ing, tool} {
				if _, err := base.CreateRelation(ctx, entity.RelationKey{From: "alice", Type: "owns", To: id}, nil); err != nil {
					t.Fatal(err)
				}
			}
		}
		recipes = append(recipes, mk(fmt.Sprintf("REC-%03d", i), "recipe", map[string]any{
			"lines": []any{map[string]any{"item": ing, "tool": tool}},
		}))
	}
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"recipe": {Properties: map[string]metamodel.PropertyDef{
				"lines": {Type: metamodel.PropertyTypeRows, Rows: &metamodel.RowsDef{
					Max: 5,
					Fields: map[string]metamodel.PropertyDef{
						"item": {Type: metamodel.PropertyTypeString},
						"tool": {Type: metamodel.PropertyTypeString},
					},
					Refs: map[string]string{"item": "uses", "tool": "needs"},
				}},
			}},
			"ingredient": {},
			"tool":       {},
		},
		Relations: map[string]metamodel.RelationDef{
			"uses":  {From: []string{"recipe"}, To: []string{"ingredient"}},
			"needs": {From: []string{"recipe"}, To: []string{"tool"}},
		},
	}
	st := storetest.NewCounting(base)
	var fm acl.FaceMatcher = st
	if failBatch {
		fm = failingBatchMatcher{st}
	}
	d, err := acl.NewDeclarative(&acl.Policy{
		Roles: map[string]acl.RoleDef{
			"owner":  {Read: []string{"ingredient", "tool"}},
			"reader": {Read: []string{"recipe"}},
		},
		Assignments:   map[string]string{"alice": "reader"},
		RoleRelations: map[string]acl.RoleRelationDef{"owns": {Confers: "owner"}},
	}, aclstore.MustNewGraph(base), fm)
	if err != nil {
		t.Fatal(err)
	}
	bound := acltest.Bind(principal.With(ctx, principal.Principal{User: "alice", Tool: principal.ToolDataEntry}), t, d)
	return recipes, meta, st, bound, d
}

// rowRefsOf asks rowRefsReadable for every reference of every recipe and
// returns how many recipes read all of theirs.
func rowRefsOf(ctx context.Context, t *testing.T, d *acl.Declarative, recipes []*entity.Entity) int {
	t.Helper()
	req, err := d.RequestFrom(ctx)
	if err != nil {
		t.Fatal(err)
	}
	readable := 0
	for i := range recipes {
		ing := rowRefsReadable(ctx, req, "ingredient", []string{fmt.Sprintf("ING-%03d", i)})
		tool := rowRefsReadable(ctx, req, "tool", []string{fmt.Sprintf("TOOL-%03d", i)})
		if ing && tool {
			readable++
		}
	}
	return readable
}

// primeRowRefs answers the references of two target types in one store call,
// and the page's reads then ask the store nothing, whatever the page size.
// A failed batch primes the references as unreadable, so the page still
// asks the store once.
func TestPrimeRowRefs_OneStoreCall(t *testing.T) {
	for _, failBatch := range []bool{false, true} {
		calls := map[int]int{}
		for _, n := range []int{10, 50} {
			recipes, meta, st, ctx, d := primeFixture(t, n, failBatch)
			st.Reset()
			ctx = primeRowRefs(ctx, meta, d, recipes)
			got := rowRefsOf(ctx, t, d, recipes)
			if c := st.Calls(); c["MatchingFaces"] != 0 || (!failBatch && c["MatchingFacesBatch"] != 1) {
				t.Errorf("fail=%v n=%d: store calls = %s, want no MatchingFaces and one batch", failBatch, n, st)
			}
			calls[n] = st.Cost().Calls
			want := (n + 1) / 2
			if failBatch {
				want = 0
			}
			if got != want {
				t.Errorf("fail=%v n=%d: %d recipes read their refs, want %d", failBatch, n, got, want)
			}
		}
		if calls[10] != calls[50] {
			t.Errorf("fail=%v: store calls grow with the page: %d at 10, %d at 50", failBatch, calls[10], calls[50])
		}
	}
}
