package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/affordances"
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
	require.Equal(t, 1, large["GraphQuery"], "the store's grouped read (memstore falls back to one GraphQuery)")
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

// A plain string property groups most hits first on the store path as on
// the Go path, with the group without a value last; an empty string and an
// absent value share that group.
func TestSearchGroups_OrderIsTheSameOnBothPaths(t *testing.T) {
	for _, hide := range []bool{false, true} {
		app, d := groupedApp(t)
		for id, owner := range map[string]any{"TKT-201": "zed", "TKT-202": "zed", "TKT-203": "amy", "TKT-204": ""} {
			seedEntity(app, &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": id, "owner": owner}})
		}
		meta := app.Meta()
		tk := meta.Entities["ticket"]
		tk.Properties["owner"] = metamodelProp("string")
		meta.Entities["ticket"] = tk
		if hide {
			setTestResolver(t, app, notEveryRow{fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"owner": true}}}})
		}
		resp, rec := searchAs(aliceCtx(), t, app, d, "type:ticket&group_by=owner")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, "zed=2[] amy=1[] -=15[]", groupLines(resp.Meta.Groups, "owner"), "hide=%v", hide)
	}
}

// An undeclared property is a 400.
func TestSearchGroups_RefusesAnUndeclaredProperty(t *testing.T) {
	app, d := groupedApp(t)
	_, rec := searchAs(aliceCtx(), t, app, d, "type:ticket&group_by=nosuch")
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
}

// notEveryRow shows the fields its verdicts show but never vouches that a
// field is visible on every row, so a grouped search takes the Go path.
type notEveryRow struct{ fakeResolver }

func (notEveryRow) FieldVisibleOnEveryRow(context.Context, string, string) bool { return false }

// hidesStatus shows every field on every row except status, so a search
// grouped by status takes the Go path while its filters and sort pass the
// field gate.
type hidesStatus struct{ notEveryRow }

func (hidesStatus) FieldVisibleOnEveryRow(_ context.Context, _, property string) bool {
	return property != "status"
}

func (h hidesStatus) FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool {
	return h.FieldVisibleOnEveryRow(ctx, entityType, property)
}

// The Go-path cap holds for a query with a sort: clause and one without
// type:, which read in bounded windows too.
func TestSearchGroups_GoPathCapHoldsForSortAndNoType(t *testing.T) {
	app, d := groupedApp(t)
	setTestResolver(t, app, hidesStatus{notEveryRow{fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"status": true}}}}})
	before := maxSearchGroupRows
	maxSearchGroupRows = 3
	t.Cleanup(func() { maxSearchGroupRows = before })
	for _, q := range []string{"type:ticket%20sort:title:asc&group_by=status", "prop:title=*&group_by=status"} {
		_, rec := searchAs(aliceCtx(), t, app, d, q)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%s: %s", q, rec.Body.String())
	}
	maxSearchGroupRows = 1000
	resp, rec := searchAs(aliceCtx(), t, app, d, "prop:title=*&group_by=status")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "open=8[] done=4[] archived=1[] -=1[]", groupLines(resp.Meta.Groups, "status"))
}

// FieldValueVisibleOnEveryRow matches FieldVisibleOnEveryRow.
func (r notEveryRow) FieldValueVisibleOnEveryRow(ctx context.Context, entityType, property string) bool {
	return r.FieldVisibleOnEveryRow(ctx, entityType, property)
}

// pastHidesStatus shows status live but hides it on an as-of read, as a
// role conferred through a relation does.
type pastHidesStatus struct{ fakeResolver }

func (r pastHidesStatus) FieldVerdicts(ctx context.Context, e *entity.Entity) FieldVerdicts {
	if affordances.IsHistoricalSubject(ctx) {
		return FieldVerdicts{Visible: map[string]bool{"title": true, "status": false}}
	}
	return r.fakeResolver.FieldVerdicts(ctx, e)
}

func (pastHidesStatus) FieldValueVisibleOnEveryRow(_ context.Context, _, property string) bool {
	return property != "status"
}

// An as-of grouped search judges the store count by the historical rule
// (BUG-BINAR2): a field the past read redacts counts in no group.
func TestSearchGroups_AsOfUsesHistoricalRule(t *testing.T) {
	app, d := groupedApp(t)
	setTestResolver(t, app, pastHidesStatus{fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"status": true}}}})
	resp, rec := searchAs(affordances.WithHistoricalSubject(aliceCtx()), t, app, d, "type:ticket&group_by=status")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Empty(t, resp.Meta.Groups)
	require.True(t, resp.Meta.GroupsPartial)
}
