package httpapi

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestSearchGroups_CountsEveryHitInListCardOrder pins the grouped search
// count: every hit counts, not only the served page, and an enum groups in
// declared order with the rows without a value last.
func TestSearchGroups_CountsEveryHitInListCardOrder(t *testing.T) {
	app, d := groupedApp(t)
	resp, rec := searchAs(aliceCtx(), t, app, d, "type:ticket&limit=1&group_by=status")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, resp.Data, 1)
	require.Equal(t, "open=8[] done=4[] archived=1[] -=1[]", groupLines(resp.Meta.Groups, "status"))
	require.False(t, resp.Meta.GroupsPartial)
}

// TestSearchGroups_HiddenValuesCountInNoGroup pins the aggregate rule: a
// value hidden by `visible:` is in no group and the answer says partial.
func TestSearchGroups_HiddenValuesCountInNoGroup(t *testing.T) {
	app, d := groupedApp(t)
	setTestResolver(t, app, fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"status": false}}})
	resp, rec := searchAs(aliceCtx(), t, app, d, "type:ticket&group_by=status")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, resp.Meta.Groups)
	require.True(t, resp.Meta.GroupsPartial)
	require.Equal(t, 14, resp.Meta.Total)
}

// A structured search over a visible property is counted in the store: one
// grouped read per type, with the same calls at 10 and 50 tickets.
func TestQueryBudget_SearchGroupsIsOneGroupedRead(t *testing.T) {
	calls := func(n int) map[string]int {
		app, counting, d, ctx := newBudgetAppPadded(t, n, 0, memstore.New(), budgetMeta())
		counting.Reset()
		resp, rec := searchAs(ctx, t, app, d, "type:ticket&limit=1&group_by=status")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotEmpty(t, resp.Meta.Groups)
		return counting.Calls()
	}
	small, large := calls(10), calls(50)
	require.Equal(t, small, large)
}

// A free text search counts its hits in Go, within the relevance cap.
func TestSearchGroups_FreeTextCountsInGo(t *testing.T) {
	app, d := groupedApp(t)
	resp, rec := searchAs(aliceCtx(), t, app, d, "legacy&group_by=status")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "archived=1[]", groupLines(resp.Meta.Groups, "status"))
}

// A Go-path count over more than maxSearchGroupRows hits is a 422.
func TestSearchGroups_GoPathIsCapped(t *testing.T) {
	app, d := groupedApp(t)
	setTestResolver(t, app, fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"status": false}}})
	before := maxSearchGroupRows
	maxSearchGroupRows = 3
	t.Cleanup(func() { maxSearchGroupRows = before })
	_, rec := searchAs(aliceCtx(), t, app, d, "type:ticket&group_by=status")
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

// A real policy hiding the property on one row takes the Go path: that row
// counts in no group, and the answer says partial.
func TestSearchGroups_PolicyHidesOneValue(t *testing.T) {
	const aclYAML = `
roles:
  viewer:
    read: [ticket]
    visible:
      ticket:
        - field: status
          when: "entity.title == 'shown'"
        - field: title
assignments:
  alice: viewer
`
	app, d := buildFieldPolicyApp(t, aclYAML)
	for id, p := range map[string]map[string]any{
		"TKT-1": {"title": "shown", "status": "open"},
		"TKT-2": {"title": "shown", "status": "open"},
		"TKT-3": {"title": "secret", "status": "done"},
	} {
		seedEntity(app, &entity.Entity{ID: id, Type: "ticket", Properties: p})
	}
	resp, rec := searchAs(aliceCtx(), t, app, d, "type:ticket&group_by=status")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "open=2[]", groupLines(resp.Meta.Groups, "status"))
	require.True(t, resp.Meta.GroupsPartial)
	require.Equal(t, 3, resp.Meta.Total)
}
