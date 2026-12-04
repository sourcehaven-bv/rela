package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// summaryApp is groupedApp with an integer `estimate` on four tickets.
func summaryApp(t *testing.T) (*App, *acl.Declarative) {
	t.Helper()
	app, d := groupedApp(t)
	meta := app.Meta()
	tk := meta.Entities["ticket"]
	tk.Properties["estimate"] = metamodelProp("integer")
	tk.Properties["scores"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}
	meta.Entities["ticket"] = tk
	ctx := context.Background()
	for id, est := range map[string]int{"TKT-001": 3, "TKT-003": 5, "TKT-002": 2, "TKT-100": 7} {
		e, err := app.store.GetEntity(ctx, entity.Ref{ID: id})
		require.NoError(t, err)
		e.Properties["estimate"] = est
		require.NoError(t, app.store.UpdateEntity(ctx, e))
	}
	return app, d
}

// summariesOf maps each group's first key to its summaries.
func summariesOf(groups []v1.ListGroup, prop string) map[string][]v1.GroupSummary {
	out := map[string][]v1.GroupSummary{}
	for _, g := range groups {
		k := "-"
		if v := g.Key[prop]; v != nil {
			k = *v
		}
		out[k] = g.Summaries
	}
	return out
}

func TestListGroups_SummariesFoldEveryRowOfAGroup(t *testing.T) {
	app, d := summaryApp(t)
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets",
		"group_by=status&per_group=1&summary=count,sum:estimate,max:estimate")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := summariesOf(resp.Meta.Groups, "status")
	require.Equal(t, []v1.GroupSummary{
		{Function: "count", Value: "8"},
		{Function: "sum", Property: "estimate", Value: "8"},
		{Function: "max", Property: "estimate", Value: "5"},
	}, got["open"])
	require.Equal(t, []v1.GroupSummary{
		{Function: "count", Value: "4"},
		{Function: "sum", Property: "estimate", Value: "2"},
		{Function: "max", Property: "estimate", Value: "2"},
	}, got["done"])
	require.Equal(t, "7", got["archived"][1].Value)
	require.Empty(t, got["-"][1].Value, "a group without values has no sum value")
}

// A count-only summary is answered from the store's group totals, the same
// counts the Go fold gives.
func TestListGroups_CountSummaryMatchesGroupTotals(t *testing.T) {
	app, d := summaryApp(t)
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=status&per_group=1&summary=count")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, resp.Meta.Groups)
	for _, g := range resp.Meta.Groups {
		require.Equal(t, []v1.GroupSummary{{Function: "count", Value: strconv.Itoa(g.Total)}}, g.Summaries)
	}
	got := summariesOf(resp.Meta.Groups, "status")
	require.Equal(t, "8", got["open"][0].Value)
	require.Equal(t, "4", got["done"][0].Value)
}

// TestListGroups_SummaryLeavesOutHiddenValues pins the aggregate rule: a
// value hidden by `visible:` is folded out and the summary says partial.
func TestListGroups_SummaryLeavesOutHiddenValues(t *testing.T) {
	app, d := summaryApp(t)
	setTestResolver(t, app, fakeResolver{fv: FieldVerdicts{Visible: map[string]bool{"estimate": false}}})
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=status&summary=sum:estimate")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	open := summariesOf(resp.Meta.Groups, "status")["open"]
	require.Equal(t, []v1.GroupSummary{{Function: "sum", Property: "estimate", Partial: true}}, open)
}

func TestListGroups_RefusesInvalidSummaries(t *testing.T) {
	app, d := summaryApp(t)
	for _, q := range []string{
		"summary=count", "group_by=status&summary=", "group_by=status&summary=sum",
		"group_by=status&summary=sum:title", "group_by=status&summary=count:estimate",
		"group_by=status&summary=median:estimate", "group_by=status&summary=count,,sum:estimate",
		"group_by=status&summary=sum:estimate,sum:estimate",
		"group_by=status&summary=sum:scores",
		"group_by=status&summary=" + strings.Repeat("count,", 200) + "count",
		"group_by=status&summary=count,sum:estimate,avg:estimate,min:estimate,max:estimate," +
			"count,sum:estimate,avg:estimate,min:estimate",
	} {
		t.Run(q, func(t *testing.T) {
			_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

// relationGroupApp gives tickets a single-valued `in_sprint` relation to
// two sprints; TKT-003 links to a sprint that does not exist.
func relationGroupApp(t *testing.T, policy *acl.Policy) (*App, *acl.Declarative) {
	t.Helper()
	app, _ := groupedApp(t)
	meta := app.Meta()
	meta.Entities["sprint"] = metamodel.EntityDef{Label: "Sprint",
		Properties:    map[string]metamodel.PropertyDef{"title": {Type: "string"}},
		PropertyOrder: []string{"title"}}
	one := 1
	meta.Relations["in_sprint"] = metamodel.RelationDef{Label: "in sprint", From: []string{"ticket"},
		To: []string{"sprint"}, MaxOutgoing: &one}
	meta.Relations["tags"] = metamodel.RelationDef{Label: "tags", From: []string{"ticket"}, To: []string{"sprint"}}
	two := 2
	meta.Relations["pair"] = metamodel.RelationDef{Label: "pair", From: []string{"ticket"}, To: []string{"sprint"},
		MaxOutgoing: &two}
	meta.Relations["sprint_of"] = metamodel.RelationDef{Label: "sprint of", From: []string{"sprint"},
		To: []string{"ticket"}, MaxOutgoing: &one}
	seedEntity(app, &entity.Entity{ID: "S1", Type: "sprint", Properties: map[string]any{"title": "One"}})
	seedEntity(app, &entity.Entity{ID: "S2", Type: "sprint", Properties: map[string]any{"title": "Two"}})
	seedRelation(app, entity.NewRelation("TKT-001", "in_sprint", "S2"))
	seedRelation(app, entity.NewRelation("TKT-002", "in_sprint", "S1"))
	seedRelation(app, entity.NewRelation("TKT-004", "in_sprint", "S2"))
	seedRelation(app, entity.NewRelation("TKT-003", "in_sprint", "S9"))
	d := mustNewACL(t, policy, app.store)
	setTestACL(t, app, d)
	return app, d
}

func TestListGroups_ByRelationGroupsByServedTarget(t *testing.T) {
	app, d := relationGroupApp(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "viewer"},
	})
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=in_sprint&per_group=0&summary=count")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "S1=1[] S2=2[] -=11[]", groupLines(resp.Meta.Groups, "in_sprint"))
	require.Equal(t, "2", summariesOf(resp.Meta.Groups, "in_sprint")["S2"][0].Value)
}

// TestListGroups_ByRelationHidesUnreadableTargets pins that a group key never
// names a target the principal cannot read: its rows have no key.
func TestListGroups_ByRelationHidesUnreadableTargets(t *testing.T) {
	app, d := relationGroupApp(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"ticket"}}},
		Assignments: map[string]string{"alice": "viewer"},
	})
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=in_sprint&per_group=0")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, "-=14[]", groupLines(resp.Meta.Groups, "in_sprint"))
}

func TestListGroups_RefusesManyValuedOrMixedRelationKeys(t *testing.T) {
	app, d := relationGroupApp(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "viewer"},
	})
	for _, q := range []string{
		"group_by=tags", "group_by=pair", "group_by=sprint_of", "group_by=status,in_sprint", "group_by=in_sprint,status",
	} {
		_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
		require.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}

// A real policy whose `visible:` grant hides `points` on one ticket: the
// visible values are summed, the hidden one is left out, and the summary
// says partial; a group with no hidden value is not partial.
func TestListGroups_SummaryFoldsOutValuesAPolicyHides(t *testing.T) {
	const aclYAML = `
roles:
  viewer:
    read: [ticket]
    visible:
      ticket:
        - field: points
          when: "entity.title == 'shown'"
        - field: title
        - field: status
assignments:
  alice: viewer
`
	app, d := buildFieldPolicyApp(t, aclYAML)
	for id, p := range map[string]map[string]any{
		"TKT-1": {"title": "shown", "status": "open", "points": 2},
		"TKT-2": {"title": "shown", "status": "open", "points": 3},
		"TKT-3": {"title": "secret", "status": "open", "points": 5},
		"TKT-4": {"title": "shown", "status": "done", "points": 1},
	} {
		seedEntity(app, &entity.Entity{ID: id, Type: "ticket", Properties: p})
	}
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets",
		"group_by=status&per_group=0&summary=count,sum:points")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := summariesOf(resp.Meta.Groups, "status")
	require.Equal(t, []v1.GroupSummary{
		{Function: "count", Value: "3"},
		{Function: "sum", Property: "points", Value: "5", Partial: true},
	}, got["open"])
	require.Equal(t, []v1.GroupSummary{
		{Function: "count", Value: "1"},
		{Function: "sum", Property: "points", Value: "1"},
	}, got["done"])
}

// Group keys with separators in their values never collide.
func TestGroupKeyText_DoesNotCollide(t *testing.T) {
	a := []store.GroupValue{{Value: "a\x001b", Present: true}, {Value: "c", Present: true}}
	b := []store.GroupValue{{Value: "a", Present: true}, {Value: "b\x001c", Present: true}}
	require.NotEqual(t, groupKeyText(a), groupKeyText(b))
	require.NotEqual(t, groupKeyText([]store.GroupValue{{}}), groupKeyText([]store.GroupValue{{Present: true}}))
}

// summaryText writes floats in plain decimal.
func TestSummaryText_PlainDecimal(t *testing.T) {
	require.Equal(t, "1000000000000000000000", summaryText(1e21))
	require.Equal(t, "14.5", summaryText(14.5))
	require.Empty(t, summaryText(nil))
	require.Equal(t, "7", summaryText(int64(7)))
}

// A long summary parameter is refused before it is split, and the error
// does not echo it.
func TestListGroups_LongSummaryIsNotEchoed(t *testing.T) {
	app, d := summaryApp(t)
	long := strings.Repeat("count,", 200) + "count"
	_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=status&summary="+long)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.NotContains(t, rec.Body.String(), long)
	require.Less(t, rec.Body.Len(), 1024)
}

// A grouped read that folds every row refuses a list over maxGroupFoldRows
// with 422; a count-only summary keeps the grouped read and is not capped.
// The answer of a read under the cap is bounded by the group cap and eight
// summaries per group.
func TestListGroups_FoldIsCappedAtMaxGroupFoldRows(t *testing.T) {
	app, d := summaryApp(t)
	before := maxGroupFoldRows
	maxGroupFoldRows = 5
	t.Cleanup(func() { maxGroupFoldRows = before })
	worst := "group_by=status&per_group=0&summary=count,sum:estimate,avg:estimate,min:estimate,max:estimate"
	_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", worst)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "group_too_large")
	_, rec = listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", "group_by=status&per_group=0&summary=count")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	maxGroupFoldRows = 1000
	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", worst)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.LessOrEqual(t, len(resp.Meta.Groups), store.MaxGroupCount)
	for _, g := range resp.Meta.Groups {
		require.LessOrEqual(t, len(g.Summaries), maxGroupSummaries)
	}
}
