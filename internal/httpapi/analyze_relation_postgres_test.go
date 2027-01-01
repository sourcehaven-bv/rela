//go:build postgres

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// At 850 tickets the fixture holds 1,960 entities and 4,423 edges.
// There are five distinct feature targets. Larger scans cross iterator pages.
func TestAnalyzeRelationBudgetPostgres(t *testing.T) {
	for _, n := range []int{10, 50, 850} {
		_, dsn := conflictTestSchema(t)
		st := openPGStore(t, dsn)
		meta := relationBudgetMeta()
		app, _, d, ctx := fieldBudgetOn(t, n, st, meta)
		if n == 850 {
			for i := range 929 {
				e := entity.New(fmt.Sprintf("Fextra%d", i), "feature")
				e.SetString("title", e.ID)
				if err := st.CreateEntity(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
		}
		ctx = gateCtxFor(ctx, t, d)
		budget := analysisSQLBudget(n)
		assertColdAnalysis(ctx, t, app, n, budget["request"])
		delete(budget, "request")
		svc := app.analyzeAPI.svc
		measure := func(
			name string, stage func(context.Context, *metamodel.Metamodel) AnalysisSection, m *metamodel.Metamodel,
		) {
			q, stats := store.WithQueryStats(ctx)
			start := time.Now()
			result := stage(q, m)
			t.Logf("n=%d %s SQL=%d DB=%v elapsed=%v issues=%d",
				n, name, stats.Queries(), stats.Duration(), time.Since(start), len(result.Issues))
			limit, ok := budget[name]
			require.True(t, ok, "unexpected stage %q", name)
			delete(budget, name)
			require.LessOrEqual(t, stats.Queries(), limit, "n=%d %s", n, name)
			if limit > 0 {
				require.Positive(t, stats.Queries(), "unmeasured stage %s", name)
			}
			if name == "ticket-feature" {
				assertFeatureIssues(t, result, n)
			}
		}
		measure("properties", svc.analyzeProperties, meta)
		measure("cardinality", svc.analyzeCardinality, meta)
		for _, rule := range meta.Validations {
			m := relationBudgetMeta()
			m.Validations = []metamodel.ValidationRule{rule}
			measure(rule.Name, svc.analyzeValidations, m)
		}
		measure("orphans", svc.analyzeOrphans, meta)
		measure("duplicates", svc.analyzeDuplicates, meta)
		measure("gaps", svc.analyzeGaps, meta)
		require.Empty(t, budget, "unmeasured stages")
	}
}

func analysisSQLBudget(n int) map[string]int64 {
	if n == 850 {
		return map[string]int64{
			"request": 120, "properties": 18, "cardinality": 0,
			"ticket-done": 20, "ticket-feature": 30, "orphans": 23, "duplicates": 18, "gaps": 18,
		}
	}
	return map[string]int64{
		"request": 40, "properties": 4, "cardinality": 0,
		"ticket-done": 10, "ticket-feature": 16, "orphans": 2, "duplicates": 4, "gaps": 4,
	}
}

func assertColdAnalysis(ctx context.Context, t *testing.T, app *App, n int, limit int64) {
	t.Helper()
	q, stats := store.WithQueryStats(ctx)
	req := httptest.NewRequestWithContext(q, http.MethodGet, "/api/v1/_analyze", http.NoBody)
	rec := httptest.NewRecorder()
	app.analyzeAPI.handleV1Analyze(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var got APIAnalysisResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	t.Logf("request n=%d SQL=%d checks=%v truncated=%v", n, stats.Queries(), got.ByCheck, got.TruncatedChecks)

	require.Positive(t, stats.Queries())
	require.LessOrEqual(t, stats.Queries(), limit, "n=%d request", n)
	if n == 850 {
		require.Equal(t, map[string]int{"Validations": maxSectionIssues, "Orphans": maxSectionIssues}, got.ByCheck)
		require.ElementsMatch(t, []string{"Validations", "Orphans"}, got.TruncatedChecks)
		return
	}
	require.Equal(t, map[string]int{"Validations": n/2 + n - n/5}, got.ByCheck)
	require.Empty(t, got.TruncatedChecks)
}
