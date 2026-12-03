package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// An ACL `visible:` grant whose `when:` uses related() is answered once per
// page, not once per row (TKT-205V2N): the reads prime the grant traversals
// before they redact the rows and omit the hidden fields' row tokens
// (BUG-L3NOZPV).
func TestQueryBudget_ListPageACLRelatedWhenIsSizeIndependent(t *testing.T) {
	run := func(n, pad int) *storetest.Counting {
		app, counting, _, ctx := newBudgetAppPadded(t, n, pad, memstore.New(), budgetMeta())
		d := mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read: []string{"*"}, Create: []string{"ticket"}, Update: []string{"ticket"}, Delete: []string{"ticket"},
				Visible: map[string][]acl.FieldGrant{"ticket": {
					{Field: "title"},
					{Field: "status", When: "related(entity, 'implements', { title = 'Feature 1' })"},
				}},
			}},
			Assignments: map[string]string{"T1": "editor"},
		}, app.store)
		setTestACL(t, app, d)
		res, err := ResolverFromProfile("", app.Meta(), app.store, d, nil)
		if err != nil {
			t.Fatal(err)
		}
		setTestResolver(t, app, res)
		counting.Reset()

		resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", "per_page=100")
		if rec.Code != http.StatusOK || len(resp.Data) < 10 {
			t.Fatalf("list: %d, %d rows", rec.Code, len(resp.Data))
		}
		for _, row := range resp.Data {
			assertStatusVerdict(t, row)
		}
		return counting
	}
	counts := make([]int, 0, 2)
	var detail string
	for _, n := range []int{10, 50} {
		counting := run(n, 0)
		counts = append(counts, counting.Calls()["MatchingFaces"])
		detail = counting.String()
	}
	if counts[0] != counts[1] || counts[1] != 1 {
		t.Fatalf("MatchingFaces = %d at 10 rows, %d at 50; want 1 at both (%s)", counts[0], counts[1], detail)
	}
	storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) {
		counting := run(10, pad)
		return counting.Cost(), counting.String()
	})
}

// A single GET evaluates the grants several times (strip, `_fields`,
// `_relations`); the traversal behind them is answered once. The baseline is
// the same GET under a grant that does not traverse.
func TestQueryBudget_GetEntityACLRelatedWhenBindsOnce(t *testing.T) {
	get := func(when string) int {
		app, counting, _, ctx := newBudgetAppOn(t, 10, memstore.New())
		d := mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read: []string{"*"}, Update: []string{"ticket"},
				Visible: map[string][]acl.FieldGrant{"ticket": {
					{Field: "title"},
					{Field: "status", When: when},
				}},
			}},
			Assignments: map[string]string{"T1": "editor"},
		}, app.store)
		setTestACL(t, app, d)
		res, err := ResolverFromProfile("", app.Meta(), app.store, d, nil)
		if err != nil {
			t.Fatal(err)
		}
		setTestResolver(t, app, res)
		counting.Reset()
		rec := getEntityAs(ctx, t, app, d, "ticket", "tickets", "TKT-0001", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}
		return counting.Calls()["MatchingFaces"]
	}
	base := get("entity.title == 'x'")
	if n := get("related(entity, 'implements', { title = 'Feature 1' })"); n != base+1 {
		t.Fatalf("MatchingFaces = %d, want %d (baseline %d plus one traversal)", n, base+1, base)
	}
}

// assertStatusVerdict checks a row's status visibility against the fixture:
// ticket i implements feature i%5+1, so every fifth ticket implements
// Feature 1 and only those show their status.
func assertStatusVerdict(t *testing.T, row v1.Entity) {
	t.Helper()
	if strings.HasPrefix(row.ID, "TKT-P") {
		return // padding (newBudgetAppPadded) implements nothing
	}
	var i int
	if _, err := fmt.Sscanf(row.ID, "TKT-%04d", &i); err != nil {
		t.Fatal(err)
	}
	_, shown := row.Properties["status"]
	want := i%5 == 0
	if shown != want {
		t.Errorf("%s: status shown = %v, want %v", row.ID, shown, want)
	}
	if row.Versions == nil {
		t.Fatalf("%s: no _versions", row.ID)
	}
	if _, tok := row.Versions.Properties["status"]; tok != want {
		t.Errorf("%s: status token = %v, want %v", row.ID, tok, want)
	}
}

// A list `?q=` under a field-hiding policy (BUG-WJSYQT) drops a hit whose
// text matched only fields the reader cannot see. The `visible:` grants are
// compiled into the search query, so neither the list's own reads nor the
// field check grow with the number of hits: no hit is loaded a second time
// and the `when:` traversal runs once per page, not once per hit.
func TestQueryBudget_ListFreeTextUnderFieldHiding(t *testing.T) {
	type sample struct{ fixed, entityLoads, traversals int }
	run := func(n, pad int) *storetest.Counting {
		app, counting, _, ctx := newBudgetAppPadded(t, n, pad, memstore.New(), budgetMeta())
		d := mustNewACL(t, &acl.Policy{
			Roles: map[string]acl.RoleDef{"editor": {
				Read: []string{"*"},
				Visible: map[string][]acl.FieldGrant{"ticket": {
					{Field: "title"},
					{Field: "status", When: "related(entity, 'implements', { title = 'Feature 1' })"},
				}},
			}},
			Assignments: map[string]string{"T1": "editor"},
		}, app.store)
		setTestACL(t, app, d)
		res, err := ResolverFromProfile("", app.Meta(), app.store, d, nil)
		if err != nil {
			t.Fatal(err)
		}
		setTestResolver(t, app, res)
		counting.Reset()

		resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", "q=Ticket&per_page=100")
		if rec.Code != http.StatusOK || len(resp.Data) != n {
			t.Fatalf("list ?q=: %d, %d rows, want %d (%s)", rec.Code, len(resp.Data), n, rec.Body)
		}
		// "open" matches only status, whose grant is conditional, so every hit
		// needs the grant's verdict: open tickets (even i) that implement
		// Feature 1 (i%5 == 0), one in ten. A lazy per-hit verdict would show
		// up here and not under "Ticket", which the unconditional title grant
		// admits without asking.
		resp, rec = listEntitiesAs(ctx, t, app, d, "ticket", "tickets", "q=open&per_page=100")
		if rec.Code != http.StatusOK || len(resp.Data) != n/10 {
			t.Fatalf("list ?q=open: %d, %d rows, want %d (%s)", rec.Code, len(resp.Data), n/10, rec.Body)
		}
		return counting
	}
	var got []sample
	var detail string
	for _, n := range []int{10, 50} {
		counting := run(n, 0)
		calls := counting.Calls()
		got = append(got, sample{
			fixed:       counting.Reads() - calls["GetEntity"] - calls["MatchingFaces"],
			entityLoads: calls["GetEntity"],
			traversals:  calls["MatchingFaces"],
		})
		detail = counting.String()
	}
	if got[0].fixed != got[1].fixed {
		t.Errorf("list reads grow with hits: %d at 10, %d at 50 (%s)", got[0].fixed, got[1].fixed, detail)
	}
	for i, n := range []int{10, 50} {
		if got[i].entityLoads != 0 {
			t.Errorf("at %d hits: %d field-check entity loads, want 0 (%s)", n, got[i].entityLoads, detail)
		}
	}
	if got[0].traversals != got[1].traversals {
		t.Errorf("field-check traversals grow with hits: %d at 10, %d at 50 (%s)",
			got[0].traversals, got[1].traversals, detail)
	}
	// A `?q=` list reads its hits by id, not the whole type (TKT-F2EJQY8),
	// so the rows it reads do not grow with the store either.
	assertScaleFreeIndexed(t, func(pad int) (storetest.Cost, string) {
		counting := run(budgetRowsN, pad)
		return counting.Cost(), counting.String()
	})
}
