package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// TestListPushdown_DateRangeMatchesGoPath seeds every stored shape a date
// can hold, bypassing write canonicalization, and requires a pushed date
// range to keep the same rows as the Go path (TKT-E647BLK). The Go path
// reads a stored date as the store does, so a hand-written YAML date counts
// and a timestamp string does not, on both.
func TestListPushdown_DateRangeMatchesGoPath(t *testing.T) {
	app := newTestAppV1(t)
	dues := []any{
		"2026-01-15", "2026-01-14", "2026-01-16", "2025-12-31",
		time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC), "2026-01-15T00:00:00Z", "2026-01-15T10:00",
		"2026-02-30", "TBD", "", 20260115, true, []string{"2026-01-15"}, nil,
	}
	for i, due := range dues {
		seedEntity(app, &entity.Entity{ID: fmt.Sprintf("TKT-%03d", i+1), Type: "ticket",
			Properties: map[string]any{"title": fmt.Sprintf("t%02d", i), "due": due}})
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store)
	setTestACL(t, app, d)
	meta := app.Meta()
	tk := meta.Entities["ticket"]
	tk.Properties["due"] = metamodelProp("date")
	meta.Entities["ticket"] = tk

	for _, rq := range []string{
		"filter%5Bdue%5D%5Bgte%5D=2026-01-15", "filter%5Bdue%5D%5Bgt%5D=2026-01-15",
		"filter%5Bdue%5D%5Blt%5D=2026-01-15", "filter%5Bdue%5D%5Blte%5D=2026-01-15",
		"filter%5Bdue%5D%5Bgte%5D=2026-01-01&filter%5Bdue%5D%5Blt%5D=2026-01-16",
	} {
		t.Run(rq, func(t *testing.T) {
			q := rq + "&sort=title&per_page=100"
			resp, rec := listEntitiesAs(aliceCtx(), t, app, d, "ticket", "tickets", q)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			wantIDs, wantTotal := goPath(gateCtxFor(aliceCtx(), t, d), t, app, "ticket", parseQuery(q), 1, 100)
			var gotIDs []string
			for _, e := range resp.Data {
				gotIDs = append(gotIDs, e.ID)
			}
			if !slices.Equal(gotIDs, wantIDs) || resp.Meta.Total != wantTotal {
				t.Errorf("pushed %v (total %d), go %v (total %d)", gotIDs, resp.Meta.Total, wantIDs, wantTotal)
			}
			if len(wantIDs) == 0 {
				t.Errorf("no rows: the case proves nothing")
			}
			if strings.Contains(strings.Join(wantIDs, ","), "TKT-008") {
				t.Errorf("a timestamp string in a date property counted: %v", wantIDs)
			}
		})
	}
}
