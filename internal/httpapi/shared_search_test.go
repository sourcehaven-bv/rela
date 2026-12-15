package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/search"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// countedSearcher counts the searches it passes on.
type countedSearcher struct {
	search.VisibleSearcher
	calls *int
}

func (c countedSearcher) SearchVisible(
	ctx context.Context, q search.Query, scope map[string]search.TypeScope,
) iter.Seq2[search.Hit, error] {
	*c.calls++
	return c.VisibleSearcher.SearchVisible(ctx, q, scope)
}

// manyTypesApp serves types entity types "t0", "t1" and on, each with rows
// rows that match "alpha", as the list and the query "all".
func manyTypesApp(t *testing.T, types int, rows func(typ int) int) (h http.Handler, calls *int) {
	t.Helper()
	meta := &metamodel.Metamodel{Entities: map[string]metamodel.EntityDef{}}
	names := make([]string, types)
	for i := range names {
		names[i] = fmt.Sprintf("t%d", i)
		meta.Entities[names[i]] = metamodel.EntityDef{
			Label: names[i], IDPrefix: fmt.Sprintf("T%d-", i),
			Properties:    map[string]metamodel.PropertyDef{"title": {Type: "string"}},
			PropertyOrder: []string{"title"},
		}
	}
	cfg := &Config{
		Queries: map[string]dataentryconfig.Query{"all": {EntityTypes: names}},
		Lists:   map[string]dataentryconfig.List{"all": {ListTypes: dataentryconfig.ListTypes{EntityTypes: names}}},
	}
	if types == 1 {
		cfg.Queries["all"] = dataentryconfig.Query{EntityType: names[0]}
		cfg.Lists["all"] = dataentryconfig.List{EntityType: names[0]}
	}
	app := newAppFromParts(cfg, meta, newFixture())
	wireRealViewConditions(t, app)
	for i, name := range names {
		for j := range rows(i) {
			seedEntity(app, &entity.Entity{
				ID: fmt.Sprintf("T%d-%d", i, j), Type: name, Properties: map[string]any{"title": "alpha"},
			})
		}
	}
	calls = new(int)
	app.visibleSearcher = countedSearcher{app.visibleSearcher, calls}
	return uiRouter(app), calls
}

// TestTextSearch_RunsOncePerRequest pins that the number of text searches of
// a request does not grow with the entity types it reads, nor with a count
// per group beside the page.
func TestTextSearch_RunsOncePerRequest(t *testing.T) {
	for _, types := range []int{1, 20} {
		h, calls := manyTypesApp(t, types, func(int) int { return 2 })
		for _, target := range []string{
			"_queries/all/rows?q=alpha", "_lists/all/rows?q=alpha",
			"_search?q=alpha&group_by=title", "_search?q=alpha&group_by=title&limit=1",
			"_search?q=alpha+prop:title=alpha&group_by=title",
		} {
			*calls = 0
			rec := getPage(t, h, "/api/v1/"+target)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, 1, *calls, "%s over %d types", target, types)
			var resp v1.ListResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			if len(resp.Meta.Groups) > 0 {
				require.Equal(t, 2*types, resp.Meta.Groups[0].Total, target)
			} else {
				require.Equal(t, 2*types, resp.Meta.Total, target)
			}
		}
	}
}

// TestTextSearch_LimitsEachType pins that a type with more matches than a
// search returns does not take matches from another type.
func TestTextSearch_LimitsEachType(t *testing.T) {
	h, _ := manyTypesApp(t, 3, func(typ int) int { return []int{maxSearchResults + 5, 0, 3}[typ] })
	for _, target := range []string{"_queries/all/rows?q=alpha", "_lists/all/rows?q=alpha"} {
		rec := getPage(t, h, "/api/v1/"+target)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp v1.ListResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, maxSearchResults+3, resp.Meta.Total, target)
	}
}
