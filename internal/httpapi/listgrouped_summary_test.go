package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// summaryApp is groupedApp with an integer `estimate` on four tickets.
func summaryApp(t *testing.T) (*App, *acl.Declarative) {
	t.Helper()
	app, d := groupedApp(t)
	meta := app.Meta()
	tk := meta.Entities["ticket"]
	tk.Properties["estimate"] = metamodelProp("integer")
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
	for _, q := range []string{"group_by=tags", "group_by=status,in_sprint"} {
		_, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
		require.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}
