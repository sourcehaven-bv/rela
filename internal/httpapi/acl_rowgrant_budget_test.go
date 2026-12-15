package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

// A list page judges the conditions of its roles once per page, for the
// `_actions` and the field verdicts of every row together (TKT-3X3P163).
func TestQueryBudget_ListPageRowGrantsIsSizeIndependent(t *testing.T) {
	run := func(n, pad int) *storetest.Counting {
		app, counting, _, ctx := newBudgetAppPadded(t, n, pad, memstore.New(), budgetMeta())
		policy, err := acl.LoadPolicyBytes([]byte(`
roles:
  editor:
    read: [{type: ticket, when: "entity.status == 'open'"}, feature]
    update: [{type: ticket, when: "entity.title == 'Zpad 00001'"}]
    delete: [ticket]
    visible: {ticket: [{field: title}, {field: status}]}
    fields: {ticket: [{field: title}]}
assignments: {T1: editor}
`))
		require.NoError(t, err)
		acltest.CompileRowConditions(t, policy)
		d := mustNewACL(t, policy, app.store)
		setTestACL(t, app, d)
		res, err := ResolverFromProfile("", app.Meta(), app.store, d, nil)
		require.NoError(t, err)
		setTestResolver(t, app, res)
		counting.Reset()

		resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", "per_page=100")
		require.Equal(t, http.StatusOK, rec.Code)
		require.NotEmpty(t, resp.Data)
		for _, row := range resp.Data {
			require.Equal(t, row.Properties["title"] == "Zpad 00001", row.Actions["update"], row.ID)
			require.True(t, row.Actions["delete"])
		}
		return counting
	}
	var counts []int
	for _, n := range []int{10, 50} {
		calls := run(n, 0).Calls()
		counts = append(counts, calls["MatchingFaces"]+calls["MatchingFacesBatch"])
	}
	require.Equal(t, counts[0], counts[1], "condition reads must not grow with the page")
	require.LessOrEqual(t, counts[1], 2)
	storetest.AssertScaleFree(t, func(pad int) (storetest.Cost, string) {
		counting := run(10, pad)
		return counting.Cost(), counting.String()
	})
}
