package visibility_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// rowGateTypes are the endpoint types of the budget fixture. Alice reads the
// first three through relations she owns, and note through a global grant.
var rowGateTypes = []string{"project", "task", "doc", "note"}

// rowGateFixture holds a counting store, a gate and the fixture's rows.
type rowGateFixture struct {
	st   *storetest.Counting
	gate visibility.DeclarativeGate
	rels []*entity.Relation
	rows []*entity.Entity
}

// newRowGateFixture seeds n relations whose endpoints cycle through
// rowGateTypes, plus pad unrelated rows of each type that alice also owns.
// Alice owns every even-numbered endpoint. The ctx is alice's, bound.
func newRowGateFixture(t *testing.T, n, pad int) (rowGateFixture, context.Context) {
	t.Helper()
	ctx := context.Background()
	base := memstore.New()
	mk := func(id, typ string) *entity.Entity {
		t.Helper()
		e := &entity.Entity{ID: id, Type: typ}
		if err := base.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	relate := func(from, typ, to string) {
		t.Helper()
		if _, err := base.CreateRelation(ctx, entity.RelationKey{From: from, Type: typ, To: to}, nil); err != nil {
			t.Fatal(err)
		}
	}
	mk("alice", "user")
	f := rowGateFixture{}
	for i := range n + 1 {
		typ := rowGateTypes[i%len(rowGateTypes)]
		e := mk(fmt.Sprintf("E-%03d", i), typ)
		f.rows = append(f.rows, e)
		if i%2 == 0 && typ != "note" {
			relate("alice", "owns", e.ID)
		}
	}
	for i := range n {
		f.rels = append(f.rels, &entity.Relation{From: f.rows[i].ID, Type: "links", To: f.rows[i+1].ID})
	}
	for _, typ := range rowGateTypes {
		for i := range pad {
			id := fmt.Sprintf("PAD-%s-%04d", typ, i)
			mk(id, typ)
			if typ != "note" {
				relate("alice", "owns", id)
			}
		}
	}
	f.st = storetest.NewCounting(base)
	d, err := acl.NewDeclarative(&acl.Policy{
		Roles: map[string]acl.RoleDef{
			"owner":  {Read: []string{"project", "task", "doc"}},
			"reader": {Read: []string{"note"}},
		},
		Assignments:   map[string]string{"alice": "reader"},
		RoleRelations: map[string]acl.RoleRelationDef{"owns": {Confers: "owner"}},
	}, aclstore.MustNewGraph(base), f.st)
	if err != nil {
		t.Fatal(err)
	}
	f.gate, err = visibility.NewDeclarativeGate(d, store.TrivialScope())
	if err != nil {
		t.Fatal(err)
	}
	return f, acltest.Bind(principal.With(ctx, principal.Principal{User: "alice", Tool: principal.ToolDataEntry}), t, d)
}

// readable is whether alice may read the endpoint row e of the fixture.
func readable(e *entity.Entity, i int) bool { return e.Type == "note" || i%2 == 0 }

// checkGateCalls fails t unless st saw one row-gate store call for every
// type and none per type.
func checkGateCalls(t *testing.T, st *storetest.Counting) {
	t.Helper()
	calls := st.Calls()
	if calls["MatchingFaces"] != 0 || calls["MatchingFacesBatch"] != 1 {
		t.Errorf("row gate store calls = %s, want one MatchingFacesBatch and no MatchingFaces", st)
	}
}

// EndpointsReadable and PolicyReader.Filter ask the row gate once for
// endpoints of three relation-scoped types and one global type, whatever
// the number of relations.
func TestRowGate_OneStoreCallForEveryType(t *testing.T) {
	calls := map[string]map[int]int{"endpoints": {}, "filter": {}}
	for _, n := range []int{10, 50} {
		f, ctx := newRowGateFixture(t, n, 0)
		res, err := visibility.NewResolver(f.gate, visibility.NopRedactor{}, f.st)
		if err != nil {
			t.Fatal(err)
		}
		f.st.Reset()
		got := res.EndpointsReadable(ctx, f.rels)
		checkGateCalls(t, f.st)
		calls["endpoints"][n] = f.st.Cost().Calls
		for i, ok := range got {
			want := readable(f.rows[i], i) && readable(f.rows[i+1], i+1)
			if ok != want {
				t.Errorf("n=%d rel %d: readable %v, want %v", n, i, ok, want)
			}
		}

		reader, err := visibility.NewPolicyReader(f.gate, visibility.NopRedactor{}, f.st)
		if err != nil {
			t.Fatal(err)
		}
		f.st.Reset()
		kept := reader.Filter(ctx, f.rows)
		checkGateCalls(t, f.st)
		calls["filter"][n] = f.st.Cost().Calls
		want := 0
		for i, e := range f.rows {
			if readable(e, i) {
				want++
			}
		}
		if len(kept) != want {
			t.Errorf("n=%d: Filter kept %d rows, want %d", n, len(kept), want)
		}
	}
	for op, byN := range calls {
		if byN[10] != byN[50] {
			t.Errorf("%s: store calls grow with the rows: %d at 10, %d at 50", op, byN[10], byN[50])
		}
	}
}

// The row gate reads only the rows it is asked about: rows of the same
// types that alice also owns do not add to its cost.
func TestRowGate_ScaleFree(t *testing.T) {
	storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) {
		f, ctx := newRowGateFixture(t, 12, pad)
		res, err := visibility.NewResolver(f.gate, visibility.NopRedactor{}, f.st)
		if err != nil {
			t.Fatal(err)
		}
		f.st.Reset()
		res.EndpointsReadable(ctx, f.rels)
		return f.st.Cost(), f.st.String()
	})
}
