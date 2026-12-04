package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// groupedApp is pushdownApp with `status` an enum whose declared order is
// not its byte order, and one ticket holding an undeclared value.
func groupedApp(t *testing.T) (*App, *acl.Declarative) {
	t.Helper()
	app, d := pushdownApp(t)
	meta := app.Meta()
	tk := meta.Entities["ticket"]
	tk.Properties["status"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeEnum, Values: []string{"open", "done"}}
	meta.Entities["ticket"] = tk
	seedEntity(app, &entity.Entity{ID: "TKT-100", Type: "ticket",
		Properties: map[string]any{"title": "legacy", "status": "archived"}})
	seedEntity(app, &entity.Entity{ID: "TKT-101", Type: "ticket", Properties: map[string]any{"title": "no status"}})
	return app, d
}

// groupLines renders meta.groups as "key=total[ids]" lines.
func groupLines(groups []v1.ListGroup, props ...string) string {
	var out []string
	for _, g := range groups {
		var key []string
		for _, p := range props {
			if v := g.Key[p]; v != nil {
				key = append(key, *v)
			} else {
				key = append(key, "-")
			}
		}
		out = append(out, fmt.Sprintf("%s=%d%v", strings.Join(key, ","), g.Total, g.IDs))
	}
	return strings.Join(out, " ")
}

// TestListGroups_PushedAndGoPathAgree pins the grouped read's answer, and
// that the store's grouped read and the Go pipeline's grouping give the same
// groups. A `ne` list filter that matches every row keeps the Go path.
func TestListGroups_PushedAndGoPathAgree(t *testing.T) {
	app, d := groupedApp(t)
	const want = "open=8[TKT-012 TKT-010] done=4[TKT-002 TKT-005] archived=1[TKT-100] -=1[TKT-101]"
	for _, q := range []string{
		"group_by=status&per_group=2&sort=-due",
		"group_by=status&per_group=2&sort=-due&filter%5Btitle%5D%5Bne%5D=x,y",
	} {
		t.Run(q, func(t *testing.T) {
			resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, want, groupLines(resp.Meta.Groups, "status"))
			require.Equal(t, []string{"TKT-012", "TKT-010", "TKT-002", "TKT-005", "TKT-100", "TKT-101"}, responseIDs(resp))
			require.Equal(t, 14, resp.Meta.Total)
			require.True(t, resp.Meta.HasMore)
			require.Equal(t, 2, resp.Meta.PerPage)
			require.False(t, resp.Meta.GroupsTruncated)
		})
	}
}

func TestListGroups_TwoKeysAndCountsOnly(t *testing.T) {
	app, d := groupedApp(t)
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=status,title&per_group=0&filter%5Bstatus%5D=done")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "done,Apple=1[] done,apple=1[] done,ticket 20=1[] done,ticket 3=1[]",
		groupLines(resp.Meta.Groups, "status", "title"))
	require.Empty(t, resp.Data)
	require.Equal(t, 4, resp.Meta.Total)
}

// TestListGroups_CountsOnlyReadableRows pins T1 of the threat model: alice
// reads the tickets she owns, and a group total counts no other ticket.
func TestListGroups_CountsOnlyReadableRows(t *testing.T) {
	app := newTestAppV1(t)
	meta := app.Meta()
	meta.Entities["person"] = metamodel.EntityDef{
		Label: "Person", Properties: map[string]metamodel.PropertyDef{"title": {Type: "string"}},
		PropertyOrder: []string{"title"},
	}
	meta.Relations["owns"] = metamodel.RelationDef{Label: "owns", From: []string{"person"}, To: []string{"ticket"}}
	seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
	for i, status := range []string{"open", "open", "done", "open", "done"} {
		id := fmt.Sprintf("TKT-%03d", i+1)
		seedEntity(app, &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": id, "status": status}})
		if i%2 == 0 {
			seedRelation(app, entity.NewRelation("alice", "owns", id))
		}
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:         map[string]acl.RoleDef{"owner": {Read: []string{"ticket"}}},
		RoleRelations: map[string]acl.RoleRelationDef{"owns": {Confers: "owner"}},
	}, app.store)
	setTestACL(t, app, d)
	for _, q := range []string{"group_by=status", "group_by=status&filter%5Btitle%5D%5Bne%5D=x,y"} {
		resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, "done=2[TKT-003 TKT-005] open=1[TKT-001]", groupLines(resp.Meta.Groups, "status"), q)
		require.Equal(t, 3, resp.Meta.Total, q)
	}
}

func TestListGroups_RefusesInvalidParameters(t *testing.T) {
	app, d := groupedApp(t)
	meta := app.Meta()
	tk := meta.Entities["ticket"]
	tk.Properties["estimate"] = metamodelProp("integer")
	meta.Entities["ticket"] = tk
	for _, q := range []string{
		"group_by=nope", "group_by=estimate", "group_by=status,status", "group_by=status,", "group_by=a,b,c,d",
		"group_by=status&per_group=-1", "group_by=status&per_group=101", "group_by=status&per_group=x",
		"group_by=status&page=2", "group_by=", "per_group=5", "group_by=status&per_page=10",
	} {
		t.Run(q, func(t *testing.T) {
			_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "invalid_group")
		})
	}
}

// TestQueryBudget_GroupedListIsOneRead pins the grouped read's cost on
// memstore: one store read for every group, the same at 10 and 50 tickets.
// memstore has no grouped read, so its fallback is one full GraphQuery; the
// sqlite twin pins the native read and that it does not grow with the store.
func TestQueryBudget_GroupedListIsOneRead(t *testing.T) {
	assertGroupedBudget(t, func() store.Store { return memstore.New() }, "GraphQuery", false, groupedQuery)
}

// A count summary is answered from the group totals, so it costs what the
// grouped read without it costs.
func TestQueryBudget_GroupedCountSummaryIsOneRead(t *testing.T) {
	assertGroupedBudget(t, func() store.Store { return memstore.New() }, "GraphQuery", false,
		groupedQuery+"&summary=count")
}

// The Go-path grouped reads (a sum summary, a relation key) read every row
// of the list, which is accepted debt (TKT-5SXPBL1), but their store calls
// stay constant: no per-row lookups at 10 or 50 tickets.
func TestQueryBudget_GroupedGoPathCallsAreConstant(t *testing.T) {
	meta := budgetMeta()
	tk := meta.Entities["ticket"]
	tk.Properties["points"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}
	tk.PropertyOrder = append(tk.PropertyOrder, "points")
	meta.Entities["ticket"] = tk
	one := 1
	rel := meta.Relations["assigned-to"]
	rel.MaxOutgoing = &one
	meta.Relations["assigned-to"] = rel
	for _, q := range []string{
		"group_by=status&per_group=5&summary=count,sum:points,max:points",
		"group_by=assigned-to&per_group=5",
	} {
		t.Run(q, func(t *testing.T) {
			calls := func(n int) map[string]int {
				app, counting, d, ctx := newBudgetAppPadded(t, n, 0, memstore.New(), meta)
				counting.Reset()
				resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", q)
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.NotEmpty(t, resp.Meta.Groups)
				return counting.Calls()
			}
			require.Equal(t, calls(10), calls(50))
		})
	}
}

// groupedQuery is the grouped list read the budget tests run.
const groupedQuery = "group_by=status&per_group=5"

// assertGroupedBudget runs the grouped list query over a fresh store from newStore
// and checks the read count, that read is the one call named read, and,
// when scaleFree, that rows read do not grow with unrelated rows.
func assertGroupedBudget(t *testing.T, newStore func() store.Store, read string, scaleFree bool, query string) {
	t.Helper()
	run := func(n, pad int) *storetest.Counting {
		app, counting, d, ctx := newBudgetAppPadded(t, n, pad, newStore(), budgetMeta())
		counting.Reset()
		resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", query)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotEmpty(t, resp.Meta.Groups)
		require.Equal(t, 1, counting.Calls()[read], counting.String())
		return counting
	}
	small, large := run(10, 0), run(50, 0)
	require.Equal(t, small.Reads(), large.Reads(), "%s | %s", small, large)
	require.Equal(t, groupedListBudget, large.Reads(), large.String())
	if scaleFree {
		storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) {
			counting := run(10, pad)
			return counting.Cost(), counting.String()
		})
	}
}

// groupedListBudget is a list page's budget with the count and the page read
// replaced by the one grouped read.
const groupedListBudget = listPageBudget - 1

// TestGroupSpecFor_CapsRowsPerRead pins that per_group and the group count
// together never exceed groupedRowBudget rows.
func TestGroupSpecFor_CapsRowsPerRead(t *testing.T) {
	app, _ := groupedApp(t)
	for _, tc := range []struct {
		perGroup  string
		maxGroups int
	}{
		{"0", 200}, {"1", 200}, {"5", 200}, {"25", 40}, {"100", 10},
	} {
		t.Run(tc.perGroup, func(t *testing.T) {
			spec, grouped, err := groupSpecFor(app.Meta(), "ticket",
				map[string][]string{"group_by": {"status"}, "per_group": {tc.perGroup}})
			require.NoError(t, err)
			require.True(t, grouped)
			require.Equal(t, tc.maxGroups, spec.spec.MaxGroups)
			require.LessOrEqual(t, spec.spec.PerGroup*spec.spec.MaxGroups, groupedRowBudget)
		})
	}
}
