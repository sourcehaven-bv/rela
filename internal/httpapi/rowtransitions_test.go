package httpapi

import (
	"fmt"
	"maps"
	"net/http"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// machineBudgetMeta is [budgetMeta] with ticket status as a state machine:
// closing needs a related() and a has_relation() precondition, reopening
// needs a guard.
func machineBudgetMeta() *metamodel.Metamodel {
	meta := budgetMeta()
	meta.Types = map[string]metamodel.CustomType{
		"work-status": {
			Values:  []string{"open", "done"},
			Initial: "open",
			Transitions: []metamodel.TransitionDef{
				{
					From: "open", To: "done",
					When: "related(entity, 'implements', { title = 'Feature 1' }) and has_relation(entity, 'assigned-to')",
				},
				{From: "done", To: "open", Guard: "reopen"},
			},
		},
	}
	ticket := meta.Entities["ticket"]
	ticket.Properties["status"] = metamodel.PropertyDef{Type: "work-status"}
	meta.Entities["ticket"] = ticket
	return meta
}

type rowTransitionsCase struct {
	update        []string
	statusVisible bool
}

func runRowTransitions(
	t *testing.T, n, pad int, tc rowTransitionsCase,
) (counting *storetest.Counting, moves map[string]map[string]v1.Transition) {
	t.Helper()
	app, counting, _, ctx := newBudgetAppPadded(t, n, pad, memstore.New(), machineBudgetMeta())
	visible := []acl.FieldGrant{{Field: "title"}}
	if tc.statusVisible {
		visible = append(visible, acl.FieldGrant{Field: "status"})
	}
	d := mustNewACL(t, &acl.Policy{
		Roles: map[string]acl.RoleDef{
			"editor": {
				Read: []string{"*"}, Update: tc.update,
				Visible: map[string][]acl.FieldGrant{"ticket": visible},
			},
			"assignee": {Update: []string{"ticket"}, Permissions: []string{"reopen"}},
		},
		Assignments:         map[string]string{"T1": "editor"},
		RoleRelations:       map[string]acl.RoleRelationDef{"assigned-to": {Confers: "assignee"}},
		InheritRolesThrough: []string{"in-epic"},
	}, app.store)
	setTestACL(t, app, d)
	res, err := ResolverFromProfile("", app.Meta(), app.store, d, nil)
	if err != nil {
		t.Fatal(err)
	}
	setTestResolver(t, app, res)
	counting.Reset()
	resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", "per_page=100&field_verdicts=status")
	if rec.Code != http.StatusOK || len(resp.Data) < 10 {
		t.Fatalf("list: %d, %d rows", rec.Code, len(resp.Data))
	}
	moves = map[string]map[string]v1.Transition{}
	for _, row := range resp.Data {
		if row.Transitions == nil {
			continue
		}
		got := map[string]v1.Transition{}
		for _, tr := range (*row.Transitions)["status"] {
			got[tr.To] = tr
		}
		moves[row.ID] = got
	}
	return counting, moves
}

func allowedOf(got map[string]v1.Transition) map[string]bool {
	out := map[string]bool{}
	for to, tr := range got {
		out[to] = tr.Allowed
	}
	return out
}

// `?field_verdicts=status` on a state-machine field gives each list row its
// `_transitions` (TKT-NW8022P), and the page reads the graph for the
// `when:`s and the guards once, not once per row.
func TestQueryBudget_ListRowTransitions(t *testing.T) {
	_, moves := runRowTransitions(t, 10, 0, rowTransitionsCase{update: []string{"ticket"}, statusVisible: true})
	if len(moves) == 0 {
		t.Fatal("no row carries _transitions")
	}
	for id, got := range moves {
		var i int
		if _, err := fmt.Sscanf(id, "TKT-%04d", &i); err != nil {
			continue
		}
		want := map[string]bool{"done": i%5 == 0}
		if i%2 == 1 {
			want = map[string]bool{"open": false}
		}
		if !maps.Equal(allowedOf(got), want) {
			t.Errorf("%s: moves %v, want %v", id, allowedOf(got), want)
		}
	}

	var calls []int
	for _, n := range []int{10, 50} {
		counting, _ := runRowTransitions(t, n, 0, rowTransitionsCase{update: []string{"ticket"}, statusVisible: true})
		total := 0
		for _, c := range counting.Calls() {
			total += c
		}
		calls = append(calls, total)
	}
	if calls[0] != calls[1] {
		t.Fatalf("store calls = %d at 10 rows, %d at 50; want equal", calls[0], calls[1])
	}
	storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) {
		counting, _ := runRowTransitions(t, 10, pad, rowTransitionsCase{update: []string{"ticket"}, statusVisible: true})
		return counting.Cost(), counting.String()
	})
}

// A hidden machine field carries no `_transitions`, because its moves would
// reveal its value.
func TestListRowTransitions_HiddenField(t *testing.T) {
	_, moves := runRowTransitions(t, 10, 0, rowTransitionsCase{update: []string{"ticket"}})
	for id, got := range moves {
		if len(got) > 0 {
			t.Errorf("%s: hidden status leaks moves %v", id, got)
		}
	}
}
