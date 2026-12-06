package queryplan_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/predicatefns"
	"github.com/Sourcehaven-BV/rela/internal/queryplan"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// dateDiffValues are the stored values of a date property the date
// differential seeds: canonical days, malformed and impossible days, other
// types, and the time.Time a file backend decodes from an unquoted date.
// RFC 3339 strings are left out: Go reads them and the store does not,
// which canonical writes and the canonicalize_dates step remove.
var dateDiffValues = []any{
	"absent", nil, "", "2026-12-03", "2026-12-04", "2026-12-05", "0000-01-01", "9999-12-31",
	"2026-02-30", "2026-13-01", "2026-1-1", "TBD", 3, true, []any{"2026-12-04"},
	time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), time.Date(2024, 2, 29, 0, 0, 0, 0, time.UTC),
}

// dateDiffLeaves are the date comparisons the generator combines.
var dateDiffLeaves = []string{
	"entity.due < today()", "entity.due <= today()", "entity.due > today()", "entity.due >= today()",
	"entity.due == today()", "entity.due ~= today()", "today() > entity.due",
	"entity.due < now()", "entity.due <= now()", "entity.due > now()", "entity.due >= now()", "now() <= entity.due",
	"entity.due == '2026-12-04'", "entity.due ~= '2026-12-05'", "entity.due < '2026-12-05'",
	"entity.due >= '2024-02-29'", "'2026-12-04T12:00:00Z' < entity.due", "entity.due <= '2026-12-04T12:00:00Z'",
	"entity.due > '2026-12-04T00:00:00+02:00'", "entity.status == 'a'",
}

// TestLowerCondition_DatesAgreeWithEvaluator is the date differential
// (TKT-4Z2BIRG): Go with LoweringSemantics at a fixed read time against
// the lowered store query at the same read time, at midnight and later.
func TestLowerCondition_DatesAgreeWithEvaluator(t *testing.T) {
	meta := conditionMeta()
	ctx := context.Background()
	st := memstore.New()
	var rows []*entity.Entity
	for i, v := range dateDiffValues {
		e := entity.New(fmt.Sprintf("T-%02d", i), "task")
		e.Properties["status"] = []string{"a", "b"}[i%2]
		if v != "absent" {
			e.Properties["due"] = v
		}
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, e)
	}
	for _, now := range []time.Time{
		time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC),
		time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC),
	} {
		ev := predicatefns.NewEvaluatorWithClock(meta, func() time.Time { return now }).LoweringSemantics()
		for i := range 300 {
			rng := rand.New(rand.NewPCG(uint64(i), 0xDA7E))
			src := genCondition(rng, dateDiffLeaves, 0)
			prog, err := ev.CompileWithCurrentUser("task", src)
			if err != nil {
				t.Fatalf("compile %q: %v", src, err)
			}
			var want []string
			for _, e := range rows {
				ok, mErr := ev.Matches(ctx, prog, "task", e.ID, e.Properties)
				if mErr != nil {
					t.Fatalf("%q on %s (%v): Go evaluation failed: %v", src, e.ID, e.Properties, mErr)
				}
				if ok {
					want = append(want, e.ID)
				}
			}
			lowered, err := queryplan.LowerConditionExplained(prog, meta, "task", queryplan.Request{ReadTime: now})
			if err != nil {
				var unsupported *queryplan.UnsupportedConditionError
				if errors.As(err, &unsupported) && strings.Contains(unsupported.Reason, "time of day") {
					continue
				}
				t.Fatalf("%q did not lower: %v", src, err)
			}
			got := runLowered(t, st, meta, lowered)
			if !slices.Equal(want, got) {
				t.Errorf("now %s, %q:\n  go    %v\n  store %v", now.Format(time.RFC3339), src, want, got)
			}
		}
	}
}

// TestLowerCondition_DateLeaves pins the store predicate each date
// comparison lowers to.
func TestLowerCondition_DateLeaves(t *testing.T) {
	meta := conditionMeta()
	now := time.Date(2026, 12, 4, 15, 30, 0, 0, time.FixedZone("CET", 3600))
	ev := predicatefns.NewEvaluator(meta).LoweringSemantics()
	leaf := func(op store.PropOp, v string) store.PropPredicate {
		return store.PropPredicate{Property: "due", Op: op, Value: v, Kind: store.OrderDate}
	}
	for _, tc := range []struct {
		src  string
		want store.PropPredicate
	}{
		{"entity.due < '2026-12-04'", leaf(store.PropLess, "2026-12-04")},
		{"'2026-12-04' > entity.due", leaf(store.PropLess, "2026-12-04")},
		{"entity.due < today()", leaf(store.PropLess, "2026-12-04")},
		{"entity.due < now()", leaf(store.PropLessEqual, "2026-12-04")},
		{"entity.due >= now()", leaf(store.PropGreater, "2026-12-04")},
		{"entity.due >= today()", leaf(store.PropGreaterEqual, "2026-12-04")},
		{"entity.due > '2026-12-05T01:00:00+02:00'", leaf(store.PropGreater, "2026-12-04")},
	} {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := ev.CompileWithCurrentUser("task", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			got, err := queryplan.LowerConditionExplained(prog, meta, "task", queryplan.Request{ReadTime: now})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Props) != 1 || got.Props[0] != tc.want || got.Where != nil {
				t.Errorf("got %+v, want the one leaf %+v", got, tc.want)
			}
		})
	}
}

// TestLowerCondition_DateDeclines covers the date comparisons the store
// cannot answer, each with its reason.
func TestLowerCondition_DateDeclines(t *testing.T) {
	meta := conditionMeta()
	ev := predicatefns.NewEvaluator(meta).LoweringSemantics()
	now := time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		src    string
		req    queryplan.Request
		reason string
	}{
		{"entity.due < today()", queryplan.Request{}, "read time"},
		{"entity.due >= now()", queryplan.Request{}, "read time"},
		{"entity.due == now()", queryplan.Request{ReadTime: now}, "time of day"},
		{"entity.due ~= '2026-12-04T10:00:00Z'", queryplan.Request{ReadTime: now}, "time of day"},
		{"entity.stamp < now()", queryplan.Request{ReadTime: now}, "default YYYY-MM-DD"},
		{"entity.dutch < '01-01-2026'", queryplan.Request{ReadTime: now}, "default YYYY-MM-DD"},
	} {
		t.Run(tc.src, func(t *testing.T) {
			prog, err := ev.CompileWithCurrentUser("task", tc.src)
			if err != nil {
				t.Fatal(err)
			}
			_, err = queryplan.LowerConditionExplained(prog, meta, "task", tc.req)
			var unsupported *queryplan.UnsupportedConditionError
			if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Reason, tc.reason) {
				t.Errorf("err = %v, want a reason with %q", err, tc.reason)
			}
		})
	}
}
