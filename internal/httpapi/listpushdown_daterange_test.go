package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/readtime"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

const dateRangeSchema = `version: "1.0"
namespace: https://example.org/test#
entities:
  ticket:
    label: Ticket
    plural: tickets
    id_prefix: TKT
    properties:
      title: {type: string, required: true}
      due: {type: date}
`

// dateRangeDues are the stored shapes a date can hold, seeded past write
// canonicalization. TKT-005 and TKT-006 are unquoted YAML dates (time.Time);
// a database backend stores them as timestamp text, which has no day.
var dateRangeDues = []any{
	"2026-01-15", "2026-01-14", "2026-01-16", "2025-12-31",
	time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC),
	time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC), "2026-01-15T00:00:00Z", "2026-01-15T10:00",
	"2026-02-30", "TBD", "", 20260115, true, []string{"2026-01-15"}, nil,
}

func TestListPushdown_DateRangeMatchesGoPath(t *testing.T) {
	assertDateRangeMatchesGoPath(t, memstore.New(), true)
}

// assertDateRangeMatchesGoPath requires each pushed date range to serve
// exactly the expected rows, through the store's own query, and the Go path
// to agree (TKT-E647BLK). timeKept says whether the backend keeps a
// time.Time as a day.
func assertDateRangeMatchesGoPath(t *testing.T, base store.Store, timeKept bool) {
	t.Helper()
	meta, err := metamodel.Parse([]byte(dateRangeSchema))
	if err != nil {
		t.Fatal(err)
	}
	cfg := &dataentryconfig.Config{
		Forms: map[string]dataentryconfig.Form{}, Lists: map[string]dataentryconfig.List{},
		Views: map[string]dataentryconfig.ViewConfig{}, Kanbans: map[string]dataentryconfig.Kanban{},
	}
	counting := storetest.NewCounting(base)
	app := newAppFromParts(cfg, meta, newFixture(), appbuildtest.WithStore(counting))
	for i, due := range dateRangeDues {
		seedEntity(app, &entity.Entity{ID: fmt.Sprintf("TKT-%03d", i+1), Type: "ticket",
			Properties: map[string]any{"title": fmt.Sprintf("t%02d", i), "due": due}})
	}
	d := mustNewACL(t, &acl.Policy{
		Roles:       map[string]acl.RoleDef{"viewer": {Read: []string{"*"}}},
		Assignments: map[string]string{"alice": "viewer"},
	}, app.store)
	setTestACL(t, app, d)
	ctx := readtime.With(aliceCtx(), time.Date(2026, 1, 15, 9, 30, 0, 0, time.UTC))

	for _, tc := range []struct {
		query     string
		want      []string
		wantTimed []string
	}{
		{"filter%5Bdue%5D%5Bgte%5D=2026-01-15", []string{"TKT-001", "TKT-003"}, []string{"TKT-005", "TKT-006"}},
		{"filter%5Bdue%5D%5Bgt%5D=2026-01-15", []string{"TKT-003"}, []string{"TKT-006"}},
		{"filter%5Bdue%5D%5Blt%5D=2026-01-15", []string{"TKT-002", "TKT-004"}, nil},
		{"filter%5Bdue%5D%5Blte%5D=2026-01-15", []string{"TKT-001", "TKT-002", "TKT-004"}, []string{"TKT-005"}},
		{"filter%5Bdue%5D%5Bgte%5D=2026-01-01&filter%5Bdue%5D%5Blt%5D=2026-01-16",
			[]string{"TKT-001", "TKT-002"}, []string{"TKT-005"}},
		{"filter%5Bdue%5D%5Bgte%5D=$today", []string{"TKT-001", "TKT-003"}, []string{"TKT-005", "TKT-006"}},
		{"filter%5Bdue%5D%5Blte%5D=$today-1d", []string{"TKT-002", "TKT-004"}, nil},
	} {
		t.Run(tc.query, func(t *testing.T) {
			want := slices.Clone(tc.want)
			if timeKept {
				want = append(want, tc.wantTimed...)
				slices.Sort(want)
			}
			q := tc.query + "&sort=title&per_page=100"
			counting.Reset()
			resp, rec := listEntitiesAs(ctx, t, app, d, "ticket", "tickets", q)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if n := counting.Calls()["CountMatched"]; n != 1 {
				t.Errorf("CountMatched called %d times; the range was not pushed", n)
			}
			got := make([]string, 0, len(resp.Data))
			for _, e := range resp.Data {
				got = append(got, e.ID)
			}
			if !slices.Equal(got, want) || resp.Meta.Total != len(want) {
				t.Errorf("pushed %v (total %d), want %v", got, resp.Meta.Total, want)
			}
			goIDs, goTotal := goPath(gateCtxFor(ctx, t, d), t, app, "ticket", parseQuery(q), 1, 100)
			if !slices.Equal(goIDs, want) || goTotal != len(want) {
				t.Errorf("go path %v (total %d), want %v", goIDs, goTotal, want)
			}
		})
	}
}
