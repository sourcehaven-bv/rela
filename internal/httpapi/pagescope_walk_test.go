package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// A tab scoped by `along:` (TKT-EEPNKCM) keeps every row a walk from the
// anchor reaches: here the tickets implementing the feature and every
// ticket they block, at any depth up to max_depth.

// installWalkPage publishes a `feat` entity page whose `tickets` tab walks
// [implements, blocks*] from the feature, at most depth hops.
func installWalkPage(app *App, depth int) {
	installPagesConfig(app, map[string]dataentryconfig.List{"tickets": {EntityType: "ticket"}},
		map[string]dataentryconfig.Page{
			"feat": {PageHeader: dataentryconfig.PageHeader{Label: "Feature", EntityType: "feature"}, Tabs: []dataentryconfig.PageTab{
				{ID: "tickets", Label: "Tickets", List: "tickets", Scope: &dataentryconfig.PageTabScope{
					Along: []string{"implements", "blocks*"}, MaxDepth: depth,
				}},
			}},
		}, nil)
}

// seedWalkGraph adds to [seedPageScopeGraph] a blocks chain from TKT-003:
// TKT-003 -> TKT-005 -> TKT-006 -> TKT-003, a cycle. TKT-007 blocks
// TKT-001 but nothing reaches it from FEAT-1.
func seedWalkGraph(app *App) {
	seedPageScopeGraph(app)
	for _, id := range []string{"TKT-006", "TKT-007"} {
		seedEntity(app, &entity.Entity{ID: id, Type: "ticket", Properties: map[string]any{"title": id, "status": "open"}})
	}
	seedRelation(app, entity.NewRelation("TKT-003", "blocks", "TKT-005"))
	seedRelation(app, entity.NewRelation("TKT-005", "blocks", "TKT-006"))
	seedRelation(app, entity.NewRelation("TKT-006", "blocks", "TKT-003"))
	seedRelation(app, entity.NewRelation("TKT-007", "blocks", "TKT-001"))
}

func TestPageScopeWalk_NarrowsToDescendants(t *testing.T) {
	for _, tc := range []struct {
		name  string
		depth int
		extra []string
		want  []string
	}{
		{"every descendant, once despite the cycle", 10, nil,
			[]string{"TKT-001", "TKT-002", "TKT-003", "TKT-005", "TKT-006"}},
		{"max_depth caps the hops", 2, nil, []string{"TKT-001", "TKT-002", "TKT-003", "TKT-005"}},
		{"filters apply within the walk", 10, []string{"filter[status]", "done"}, []string{"TKT-002"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := newTestAppV1(t)
			installWalkPage(app, tc.depth)
			seedWalkGraph(app)
			resp, rec := listUngated(t, app, "tickets", "ticket", pageScopeQuery("FEAT-1", tc.extra...))
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, tc.want, scopedIDs(resp))
			require.Equal(t, len(tc.want), resp.Meta.Total)
		})
	}
}

// A ticket the reader cannot read is not walked through: what it blocks is
// neither listed nor counted, though the reader may read it.
func TestPageScopeWalk_HiddenIntermediateHidesDescendants(t *testing.T) {
	app := newTestAppV1(t)
	installWalkPage(app, 10)
	seedWalkGraph(app)
	seedEntity(app, &entity.Entity{ID: "PRJ-1", Type: "project", Properties: map[string]any{"title": "Granted"}})
	seedEntity(app, &entity.Entity{ID: "alice", Type: "person", Properties: map[string]any{"title": "Alice"}})
	seedRelation(app, entity.NewRelation("alice", "editor-of", "PRJ-1"))
	for _, id := range []string{"FEAT-1", "TKT-001", "TKT-003", "TKT-006"} {
		seedRelation(app, entity.NewRelation(id, "belongs-to", "PRJ-1"))
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:               map[string]acl.RoleDef{"editor": {Read: []string{"ticket", "feature"}}},
		RoleRelations:       map[string]acl.RoleRelationDef{"editor-of": {Confers: "editor"}},
		InheritRolesThrough: []string{"belongs-to"},
	}, app.store)
	setTestACL(t, app, d)

	resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", pageScopeQuery("FEAT-1"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, []string{"TKT-001", "TKT-003"}, scopedIDs(resp),
		"TKT-006 is readable but only reachable through the hidden TKT-005")
	require.Equal(t, 2, resp.Meta.Total)
}

// A walk over its cap is refused, never served truncated.
func TestPageScopeWalk_OverCap(t *testing.T) {
	old := pageWalkRowCap
	pageWalkRowCap = 2
	t.Cleanup(func() { pageWalkRowCap = old })
	app := newTestAppV1(t)
	installWalkPage(app, 10)
	seedWalkGraph(app)

	_, rec := listUngated(t, app, "tickets", "ticket", pageScopeQuery("FEAT-1"))
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "read_too_large")
}

// Prev/next in a walk tab walks the tab's rows.
func TestPageScopeWalk_Position(t *testing.T) {
	app := newTestAppV1(t)
	installWalkPage(app, 10)
	seedWalkGraph(app)

	scope, err := json.Marshal(ScopeDescriptor{
		Source:    "list",
		Type:      "ticket",
		ListQuery: ListQuery{Sort: "title", ScopePage: "feat", ScopeTab: "tickets", Anchor: "FEAT-1"},
	})
	require.NoError(t, err)
	q := url.Values{"id": {"TKT-005"}, "scope": {string(scope)}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/_position?"+q.Encode(), http.NoBody)
	rec := httptest.NewRecorder()
	app.entities.handleV1EntityPosition(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var pos v1.Position
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pos))
	require.Equal(t, 5, pos.Total)
	require.Equal(t, "TKT-003", pos.Prev.ID)
	require.Equal(t, "TKT-006", pos.Next.ID)
}

func TestPageScopeWalk_SidebarWire(t *testing.T) {
	app := newTestAppV1(t)
	installWalkPage(app, 10)
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store)
	setTestACL(t, app, d)

	resp, _ := sidebarFor(gateCtxFor(principalCtx("alice"), t, d), t, app, "")
	require.Equal(t, []v1.SidebarPageTab{{
		ID: "tickets", Label: "Tickets", View: "list", Target: "tickets", Scope: "along",
		Links: []v1.SidebarPageLink{{Type: "ticket", Relation: "implements", Direction: "incoming"}},
	}}, resp.Pages["feat"].Tabs)
}

// A card of an entity dashboard counts the rows a walk from the anchor
// reaches, as a tab does.
func TestEntityDashboard_WalkScope(t *testing.T) {
	app := newTestAppV1(t)
	wireRealViewConditions(t, app)
	seedWalkGraph(app)
	installEntityDashboard(app, dataentryconfig.DashboardCard{
		Title: "Tickets", List: "tickets", Display: "count",
		Scope: &dataentryconfig.PageTabScope{Along: []string{"implements", "blocks*"}, MaxDepth: 10},
	})
	require.Equal(t, 5, entityCardValue(context.Background(), t, app, "0", "FEAT-1").Total)
	require.Equal(t, 1, entityCardValue(context.Background(), t, app, "0", "FEAT-2").Total)
}
