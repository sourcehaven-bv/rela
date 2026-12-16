//go:build sqlite

package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

func init() { queryRowsStores["sqlite"] = sqliteStore }

// TestQueryRows_AsOf pins that a read at an instant answers for that instant
// for every type of the query, on the store path, on the Go path, with a
// context, and for a query with one type. After the instant, TKT-1 got the
// title "New", and TKT-2 and CMP-1 were created.
func TestQueryRows_AsOf(t *testing.T) {
	app, at := asOfApp(t)
	wireRealViewConditions(t, app)
	meta := app.State().Meta
	component := meta.Entities["component"]
	component.Properties["title"] = metamodel.PropertyDef{Type: "string"}
	seedEntity(app, &entity.Entity{ID: "CMP-1", Type: "component", Properties: map[string]any{"title": "Later", "name": "c"}})
	types := []string{"ticket", "component"}
	app.State().Cfg.Queries = map[string]dataentryconfig.Query{
		"plain":    {EntityTypes: types},
		"modified": {EntityTypes: types, Sort: []dataentryconfig.SortSpec{{Property: "modified"}}},
		"where":    {EntityTypes: types, Where: "entity.title ~= 'x'"},
		"one":      {EntityType: "ticket", Where: "entity.title ~= 'x'"},
	}
	read := func(id string, at *time.Time) map[string]any {
		target := queryRowsPrefix + id + "/rows"
		if at != nil {
			target += "?" + url.Values{AsOfParam: {at.Format(time.RFC3339Nano)}}.Encode()
		}
		rec := httptest.NewRecorder()
		uiRouter(app).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, http.NoBody))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp v1.ListResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, len(resp.Data), resp.Meta.Total)
		titles := map[string]any{}
		for _, row := range resp.Data {
			titles[row.ID] = row.Properties["title"]
		}
		return titles
	}
	for _, id := range []string{"plain", "modified", "where"} {
		require.Equal(t, map[string]any{"TKT-1": "Old"}, read(id, &at), id)
		require.Equal(t, map[string]any{"TKT-1": "New", "TKT-2": "Later", "CMP-1": "Later"}, read(id, nil), id)
	}
	require.Equal(t, map[string]any{"TKT-1": "Old"}, read("one", &at))

	seedEntity(app, &entity.Entity{ID: "TKT-3", Type: "ticket", Properties: map[string]any{"title": "Later"}})
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, path := range []string{"/api/v1/tickets", queryRowsPrefix + "one/rows"} {
		target := path + "?" + url.Values{AsOfParam: {now}, "per_page": {"1"}}.Encode()
		next := pageLinks(getPage(t, uiRouter(app), target))["next"]
		require.Equal(t, path+"?"+url.Values{AsOfParam: {now}, "per_page": {"1"}, "page": {"2"}}.Encode(), next)
		require.Equal(t, getPage(t, uiRouter(app), target+"&page=2").Body.String(),
			getPage(t, uiRouter(app), next).Body.String())
	}
}

func TestQueryParam_RelationAsOf(t *testing.T) { testRelationParamAsOf(t, sqliteStore(t)) }
