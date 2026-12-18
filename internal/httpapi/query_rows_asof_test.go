//go:build sqlite || postgres

package httpapi

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// testRelationParamAsOf pins that a read at an instant counts the edges of a
// relation param as they were then: an edge made after the instant adds no
// row to it. st is a store that keeps history.
func testRelationParamAsOf(t *testing.T, st store.Store) {
	t.Helper()
	app := newQueryRowsApp(t, st)
	app.seedTasks()
	app.seedIssues()
	app.seedPeople()
	time.Sleep(10 * time.Millisecond)
	at := time.Now().UTC()
	time.Sleep(10 * time.Millisecond)
	seedRelation(app.App, entity.NewRelation("PER-1", "assigned", "TASK-4"))

	read := func(id string, instant *time.Time) []string {
		ctx := t.Context()
		target := "p.who=PER-1"
		if instant != nil {
			var err error
			ctx, err = store.BindReadInstant(ctx, st, *instant)
			require.NoError(t, err)
			target += "&" + url.Values{AsOfParam: {instant.Format(time.RFC3339Nano)}}.Encode()
		}
		resp, rec := app.get(ctx, t, "admin", id, target)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rowIDs(resp)
	}
	for _, id := range []string{"all", "all_task"} {
		require.Contains(t, read(id, nil), "TASK-4", id)
		require.NotContains(t, read(id, &at), "TASK-4", id)
		require.Contains(t, read(id, &at), "TASK-1", id)
	}
}
