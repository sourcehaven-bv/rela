package entitymanager_test

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// ownedDecisionPolicy: owner may read the components and the decisions it
// owns, so whether a decision is visible depends on a relation, and the read
// gate must ask the store.
const ownedDecisionPolicy = `
roles:
  owner:
    read: [component, requirement]
    create: [component, requirement]
    update: [component, requirement]
    delete: [component, requirement]
    rename: [component, requirement]
  decision-owner:
    read: [decision]
assignments:
  owner: owner
role_relations:
  owns:
    confers: decision-owner
`

// edgeBudgetFixture seeds component api with n depends-on edges to
// decisions and requirement REQ-1 with n addresses edges from the same
// decisions. owner owns every other decision. The store is a counting store
// shared by the manager and the read gate.
func edgeBudgetFixture(t *testing.T, n int) (*entitymanager.Manager, *storetest.Counting) {
	t.Helper()
	base := memstore.New()
	ents := []*entity.Entity{
		entity.New("owner", "user"), entity.New("api", "component"), entity.New("REQ-1", "requirement"),
	}
	var rels []entity.RelationKey
	for i := range n {
		id := fmt.Sprintf("DEC-%03d", i)
		ents = append(ents, entity.New(id, "decision"))
		rels = append(rels,
			entity.RelationKey{From: "api", Type: "depends-on", To: id},
			entity.RelationKey{From: id, Type: "addresses", To: "REQ-1"})
		if i%2 == 0 {
			rels = append(rels, entity.RelationKey{From: "owner", Type: "owns", To: id})
		}
	}
	seedHidden(t, base, ents, rels)
	st := storetest.NewCounting(base)
	p, err := acl.LoadPolicyBytes([]byte(ownedDecisionPolicy))
	if err != nil {
		t.Fatalf("load policy: %v", err)
	}
	d, err := acl.NewDeclarative(p, aclstore.MustNewGraph(st), st)
	if err != nil {
		t.Fatalf("NewDeclarative: %v", err)
	}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store:       st,
		Meta:        parseMeta(t),
		Templater:   nopTemplater{},
		Audit:       audit.Nop{},
		ACL:         d,
		Transitions: transitions.NoTransitions(),
		FieldGate:   entitymanager.AllowAllFieldGate{},
		Copies: entitymanager.CopyDeps{
			ReadGate:   entitymanager.AllowAllCopyReadGate{},
			Visibility: allowAllCopyVisibility(t, st),
		},
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	if err != nil {
		t.Fatalf("entitymanager.New: %v", err)
	}
	return mgr, st
}

// The read check on the endpoints of a rename's incident relations costs
// the same store calls for 10 relations as for 50 (TKT-8HYMJN6): one header
// query and one gate call, however many neighbors there are.
func TestRename_EdgeVisibilityBudget(t *testing.T) {
	costs := map[int]map[string]int{}
	for _, n := range []int{10, 50} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			mgr, st := edgeBudgetFixture(t, n)
			ctx := entitymanager.BindAs(asUser("owner"), t, mgr)
			st.Reset()
			res, err := mgr.RenameEntity(ctx, "api", "gateway", entity.RenameOptions{DryRun: true})
			if err != nil {
				t.Fatalf("rename: %v", err)
			}
			if want := (n + 1) / 2; res.RelationsUpdated != want {
				t.Errorf("RelationsUpdated = %d, want %d: only owned decisions are visible", res.RelationsUpdated, want)
			}
			if st.Calls()["MatchingFaces"] != 0 || st.Calls()["MatchingFacesBatch"] == 0 {
				t.Errorf("store calls = %s: the edge check must ask the gate in a batch, never per row", st)
			}
			costs[n] = st.Calls()
		})
	}
	if fmt.Sprint(costs[10]) != fmt.Sprint(costs[50]) {
		t.Errorf("store calls grow with the relations:\n 10: %v\n 50: %v", costs[10], costs[50])
	}
}

// A cascade delete judges the visibility of every incident relation before
// it reports a denial. That check, too, costs the same store calls for 10
// relations as for 50. owner holds no delete on addresses edges from a
// decision, so the delete of REQ-1 is refused before it writes anything.
func TestCascadeDelete_EdgeVisibilityBudget(t *testing.T) {
	costs := map[int]map[string]int{}
	for _, n := range []int{10, 50} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			mgr, st := edgeBudgetFixture(t, n)
			ctx := entitymanager.BindAs(asUser("owner"), t, mgr)
			st.Reset()
			if _, err := mgr.DeleteEntity(ctx, "REQ-1", true); !errors.Is(err, acl.ErrForbidden) {
				t.Fatalf("delete = %v, want a forbidden error", err)
			}
			if st.Calls()["MatchingFaces"] != 0 || st.Calls()["MatchingFacesBatch"] == 0 {
				t.Errorf("store calls = %s: the edge check must ask the gate in a batch, never per row", st)
			}
			costs[n] = st.Calls()
		})
	}
	if fmt.Sprint(costs[10]) != fmt.Sprint(costs[50]) {
		t.Errorf("store calls grow with the relations:\n 10: %v\n 50: %v", costs[10], costs[50])
	}
}
