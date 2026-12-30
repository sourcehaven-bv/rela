//go:build postgres

package httpapi

import (
	"context"
	"fmt"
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
		svc := app.analyzeAPI.svc
		measure := func(
			name string, stage func(context.Context, *metamodel.Metamodel) AnalysisSection, m *metamodel.Metamodel,
		) {
			q, stats := store.WithQueryStats(ctx)
			start := time.Now()
			result := stage(q, m)
			t.Logf("n=%d %s SQL=%d DB=%v elapsed=%v issues=%d",
				n, name, stats.Queries(), stats.Duration(), time.Since(start), len(result.Issues))
			if name == "ticket-feature" {
				budget := 16
				if n == 850 {
					budget = 30
				}
				require.LessOrEqual(t, stats.Queries(), int64(budget))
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
	}
}
