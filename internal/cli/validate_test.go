package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/analysis"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/testutil"
	"github.com/Sourcehaven-BV/rela/internal/tracer/tracertest"
)

// validate_test.go covers only the CLI concerns:
//   - flag parsing (parseChecks — --checks syntax)
//   - one representative JSON-output shape test
//
// Validation correctness (cardinality, properties, custom rules,
// filter-by-rule/filter-by-type, warning vs error severity) is
// exercised in internal/analysis/analysis_test.go — don't duplicate
// those assertions here.

func TestParseChecks(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Label: "Ticket", IDPrefix: "TKT-"},
			"bug":    {Label: "Bug", IDPrefix: "BUG-"},
		},
		Validations: []metamodel.ValidationRule{
			{Name: "rule-one", EntityType: "ticket"},
			{Name: "rule-two", EntityType: "bug"},
			{Name: "rule-all"},
		},
	}

	tests := []struct {
		name       string
		checks     []string
		wantCard   bool
		wantProps  bool
		wantVals   bool
		wantFilter int
		wantErr    string
	}{
		{name: "empty checks", checks: []string{}},
		{name: "all", checks: []string{"all"}, wantCard: true, wantProps: true, wantVals: true},
		{name: "cardinality only", checks: []string{"cardinality"}, wantCard: true},
		{name: "properties only", checks: []string{"properties"}, wantProps: true},
		{name: "validations only", checks: []string{"validations"}, wantVals: true},
		{name: "validation with rule filter", checks: []string{"validations:rule-one"}, wantVals: true, wantFilter: 1},
		{name: "validation with entity type filter", checks: []string{"validations:@ticket"}, wantVals: true, wantFilter: 1},
		{name: "multiple validation filters", checks: []string{"validations:rule-one", "validations:@bug"}, wantVals: true, wantFilter: 2},
		{name: "combined checks", checks: []string{"cardinality", "properties"}, wantCard: true, wantProps: true},
		{name: "unknown check type", checks: []string{"unknown"}, wantErr: "unknown check type"},
		{name: "unknown validation rule", checks: []string{"validations:nonexistent"}, wantErr: "unknown validation rule"},
		{name: "unknown entity type", checks: []string{"validations:@nonexistent"}, wantErr: "unknown entity type"},
		{name: "empty validation filter", checks: []string{"validations:"}, wantErr: "empty validation filter"},
		{name: "empty entity type filter", checks: []string{"validations:@"}, wantErr: "empty entity type"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := parseChecks(tt.checks, meta)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected error containing %q, got %q", tt.wantErr, err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if result.cardinality != tt.wantCard {
				t.Errorf("cardinality = %v, want %v", result.cardinality, tt.wantCard)
			}
			if result.properties != tt.wantProps {
				t.Errorf("properties = %v, want %v", result.properties, tt.wantProps)
			}
			if result.validations != tt.wantVals {
				t.Errorf("validations = %v, want %v", result.validations, tt.wantVals)
			}
			if len(result.validationFilters) != tt.wantFilter {
				t.Errorf("validationFilters count = %d, want %d", len(result.validationFilters), tt.wantFilter)
			}
		})
	}
}

// seedAppbuildServices builds an *appbuild.Services from a seeded
// memstore using the given metamodel and seed function. Used to feed
// runValidationChecks in CLI-layer tests — that function takes
// *appbuild.Services directly because validate.go constructs its own
// services bundle for the --check pass.
func seedAppbuildServices(meta *metamodel.Metamodel, seed func(*storeSeeder)) *appbuild.Services {
	seeder := newStoreSeeder(meta)
	if seed != nil {
		seed(seeder)
	}
	return appbuildtest.New(meta, appbuildtest.WithStore(seeder.s))
}

// TestRunValidationChecks_JSONOutput exercises the CLI JSON output
// envelope once, using a cardinality violation as the trigger.
func TestRunValidationChecks_JSONOutput(t *testing.T) {
	minOne := 1
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"feature": {Label: "Feature", IDPrefix: "FEAT-"},
			"concept": {Label: "Concept", IDPrefix: "CON-"},
		},
		Relations: map[string]metamodel.RelationDef{
			"requires": {
				Label:       "Requires",
				From:        []string{"feature"},
				To:          []string{"concept"},
				MinOutgoing: &minOne,
			},
		},
	}
	meta.InitAliases()

	svc := seedAppbuildServices(meta, func(s *storeSeeder) {
		s.addEntity(testutil.EntityFor(meta, "feature").ID("FEAT-001"))
	})

	buf := withOutput(t, output.FormatJSON)

	tr := tracertest.Must(svc.Store(), store.TrivialScope())
	an, err := analysis.New(analysis.Deps{
		Store:       svc.Store(),
		Meta:        svc.Meta(),
		Tracer:      tr,
		LuaReadDeps: svc.LuaReadDeps(),
		EntityRows:  appbuild.EntityRowPicker(appbuild.CompiledWorlds(svc), svc.Meta()),
	})
	if err != nil {
		t.Fatalf("analysis.New: %v", err)
	}
	outcome, err := runValidationChecks(context.Background(), svc, an, out, meta, []string{"cardinality"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !outcome.hasErrors {
		t.Error("expected hasErrors=true")
	}
	if outcome.incomplete() {
		t.Errorf("unexpected incomplete scan: %v", outcome.scanErr)
	}

	var result output.AnalysisResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("failed to parse JSON output: %v, raw: %s", err, buf.String())
	}

	if result.Status != "error" {
		t.Errorf("status = %q, want 'error'", result.Status)
	}
	if result.Count != 1 {
		t.Errorf("count = %d, want 1", result.Count)
	}
}
