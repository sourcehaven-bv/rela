package cli

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"iter"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/analysis"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/testutil"
)

// analyze_test.go covers the CLI JSON output shape. The underlying
// analysis correctness (orphans, duplicates, cardinality, properties,
// validations) is exercised directly in internal/analysis/analysis_test.go.

// TestAnalyzeOrphansJSONOutput is the canonical CLI JSON-shape test:
// it runs one analysis command through the CLI and verifies the
// envelope (status, count) is correctly populated.
func TestAnalyzeOrphansJSONOutput(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"requirement": {
				Label:      "Requirement",
				IDPrefix:   "REQ-",
				Properties: map[string]metamodel.PropertyDef{},
			},
		},
	}
	seeder := newStoreSeeder(meta)
	seeder.addEntity(testutil.EntityFor(meta, "requirement").ID("REQ-003"))
	b := seeder.build(t)
	buf := withOutput(t, output.FormatJSON)

	cmd := &AnalyzeOrphansCmd{}
	if err := cmd.Run(context.Background(), b.analysis); err != nil {
		t.Fatalf("analyze orphans error = %v", err)
	}

	var result output.AnalysisResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal JSON: %v", err)
	}

	if result.Status != "warning" {
		t.Errorf("Expected status %q, got %q", "warning", result.Status)
	}
	if result.Count != 1 {
		t.Errorf("Expected count %d, got %d", 1, result.Count)
	}
}

// TestAnalyzeValidations_NonZeroExitOnScriptError covers RR-3H1QC:
// `rela analyze validations` must return a non-zero exit when a Lua
// rule fails to compile/run.
func TestAnalyzeValidations_NonZeroExitOnScriptError(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Label: "Ticket", IDPrefix: "TKT-",
				Properties: map[string]metamodel.PropertyDef{}},
		},
		Validations: []metamodel.ValidationRule{
			{Name: "broken", EntityType: "ticket", Lua: `if oops invalid`},
		},
	}
	seeder := newStoreSeeder(meta)
	seeder.addEntity(testutil.EntityFor(meta, "ticket").ID("TKT-001"))
	b := seeder.build(t)
	_ = withOutput(t, output.FormatTable)

	err := runValidations(context.Background(), b.read, b.analysis, analysis.Options{})

	if err == nil {
		t.Fatal("expected non-zero exit error, got nil")
	}
	var exitErr *errors.ExitError
	if !stderrors.As(err, &exitErr) {
		t.Fatalf("expected *errors.ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 1 {
		t.Errorf("exit code = %d, want 1", exitErr.Code)
	}
}

// TestAnalyzeAll_JSONIncludesScriptAndLoadErrorCounts covers
// RR-NO4VF: `analyze all --output json` must include
// validation_script_errors and validation_load_errors so CI
// consumers parsing JSON see rule failures rather than silently
// reading 0s while text output shows failures.
func TestAnalyzeAll_JSONIncludesScriptAndLoadErrorCounts(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Label: "Ticket", IDPrefix: "TKT-",
				Properties: map[string]metamodel.PropertyDef{}},
		},
		Validations: []metamodel.ValidationRule{
			{Name: "broken", EntityType: "ticket", Lua: `if oops invalid`},
			{Name: "missing", EntityType: "ticket", LuaFile: "no-such-file.lua"},
		},
	}
	seeder := newStoreSeeder(meta)
	seeder.addEntity(testutil.EntityFor(meta, "ticket").ID("TKT-001"))
	b := seeder.build(t)
	buf := withOutput(t, output.FormatJSON)

	cmd := &AnalyzeAllCmd{}
	if err := cmd.Run(context.Background(), b.read, b.analysis); err != nil {
		t.Fatalf("analyze all: %v", err)
	}

	var result output.AnalysisResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal JSON: %v", err)
	}

	details, ok := result.Details.(map[string]any)
	if !ok {
		t.Fatalf("Details is not a map: %T", result.Details)
	}
	scriptErrs, _ := details["validation_script_errors"].(float64)
	loadErrs, _ := details["validation_load_errors"].(float64)
	if scriptErrs != 1 {
		t.Errorf("validation_script_errors = %v, want 1", scriptErrs)
	}
	if loadErrs != 1 {
		t.Errorf("validation_load_errors = %v, want 1", loadErrs)
	}
	if result.Status != "error" {
		t.Errorf("Status = %q, want error (rule failures must trigger error status)", result.Status)
	}
}

// TestAnalyzeGaps covers the gaps analysis. Runs via the CLI so we
// simultaneously exercise the JSON output envelope.
func TestAnalyzeGaps(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"requirement": {
				Label:      "Requirement",
				IDPrefix:   "REQ-",
				Properties: map[string]metamodel.PropertyDef{},
			},
		},
	}
	seeder := newStoreSeeder(meta)
	seeder.addEntity(testutil.EntityFor(meta, "requirement").ID("REQ-001"))
	seeder.addEntity(testutil.EntityFor(meta, "requirement").ID("REQ-003"))
	b := seeder.build(t)
	buf := withOutput(t, output.FormatJSON)

	cmd := &AnalyzeGapsCmd{}
	if err := cmd.Run(context.Background(), b.analysis); err != nil {
		t.Fatalf("analyze gaps error = %v", err)
	}

	var result output.AnalysisResult
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("Failed to unmarshal JSON: %v", err)
	}

	if result.Status != "warning" {
		t.Errorf("Expected status %q, got %q", "warning", result.Status)
	}
	if result.Count != 1 {
		t.Errorf("Expected count %d, got %d", 1, result.Count)
	}
}

// failingCountStore wraps a store.Store and fails every ListRelations
// call, simulating a backend outage while cardinality reads its edges.
type failingCountStore struct {
	store.Store
	err error
}

func (f *failingCountStore) ListRelations(context.Context, store.RelationQuery) iter.Seq2[*entity.Relation, error] {
	return func(yield func(*entity.Relation, error) bool) {
		yield(nil, f.err)
	}
}

// TestAnalyzeCmds_CountErrorAborts pins the TKT-RNBLAC error policy at
// the CLI boundary for both cardinality surfaces: a store error must
// abort the command with the error and WITHOUT writing any output —
// especially no fabricated count-0 min violations, and no partial JSON.
func TestAnalyzeCmds_CountErrorAborts(t *testing.T) {
	one := 1
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"requirement": {
				Label:      "Requirement",
				IDPrefix:   "REQ-",
				Properties: map[string]metamodel.PropertyDef{},
			},
		},
		Relations: map[string]metamodel.RelationDef{
			"refines": {
				From: []string{"requirement"}, To: []string{"requirement"},
				MinOutgoing: &one,
			},
		},
	}
	countErr := stderrors.New("backend down")
	newBrokenBundles := func(t *testing.T) *cliBundles {
		t.Helper()
		st := memstore.New()
		if err := st.CreateEntity(context.Background(),
			testutil.EntityFor(meta, "requirement").ID("REQ-001").Build()); err != nil {
			t.Fatalf("seed entity: %v", err)
		}
		broken := &failingCountStore{Store: st, err: countErr}
		b, err := newCLIBundles(appbuildtest.New(meta, appbuildtest.WithStore(broken)))
		if err != nil {
			t.Fatalf("newCLIBundles: %v", err)
		}
		return b
	}

	t.Run("analyze cardinality", func(t *testing.T) {
		b := newBrokenBundles(t)
		buf := withOutput(t, output.FormatJSON)
		err := (&AnalyzeCardinalityCmd{}).Run(context.Background(), b.analysis)
		if !stderrors.Is(err, countErr) {
			t.Fatalf("want wrapped count error, got %v", err)
		}
		if buf.Len() != 0 {
			t.Errorf("expected no output before the error, got: %s", buf.String())
		}
	})

	t.Run("analyze all", func(t *testing.T) {
		b := newBrokenBundles(t)
		buf := withOutput(t, output.FormatJSON)
		err := (&AnalyzeAllCmd{}).Run(context.Background(), b.read, b.analysis)
		if !stderrors.Is(err, countErr) {
			t.Fatalf("want wrapped count error, got %v", err)
		}
		if buf.Len() != 0 {
			t.Errorf("expected no output before the error, got: %s", buf.String())
		}
	})
}

// TestFormatValidationViolationLine covers the table row a violation
// renders as. A Lua rule's per-entity message is what makes the finding
// actionable, so it must appear; a violation without one must not gain a
// trailing separator suggesting text that isn't there.
func TestFormatValidationViolationLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		v    analysis.ValidationViolation
		want string
	}{
		{
			name: "lua message appended",
			v: analysis.ValidationViolation{
				EntityID:    "PROCEDURE-91XS",
				EntityTitle: "Toegangsbeheer",
				Message:     "geen terugkerende taak gekoppeld",
			},
			want: "  PROCEDURE-91XS: Toegangsbeheer — geen terugkerende taak gekoppeld",
		},
		{
			name: "no message keeps the bare form",
			v: analysis.ValidationViolation{
				EntityID:    "PROCEDURE-MCBL",
				EntityTitle: "Incidentbeheer",
			},
			want: "  PROCEDURE-MCBL: Incidentbeheer",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := formatValidationViolationLine(tc.v); got != tc.want {
				t.Errorf("formatValidationViolationLine() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAnalyzeValidations_JSONCarriesRuleErrors pins BUG-7I1NIQ3: the JSON of
// `rela analyze validations` lists the rules that did not run, with the
// rule's name, beside the violations.
func TestAnalyzeValidations_JSONCarriesRuleErrors(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Label: "Ticket", IDPrefix: "TKT-",
				Properties: map[string]metamodel.PropertyDef{}},
		},
		Validations: []metamodel.ValidationRule{
			{Name: "broken", EntityType: "ticket", Lua: `if oops invalid`},
			{Name: "missing", EntityType: "ticket", LuaFile: "no-such-file.lua"},
		},
	}
	seeder := newStoreSeeder(meta)
	seeder.addEntity(testutil.EntityFor(meta, "ticket").ID("TKT-001"))
	b := seeder.build(t)
	buf := withOutput(t, output.FormatJSON)

	if err := runValidations(context.Background(), b.read, b.analysis, analysis.Options{}); err == nil {
		t.Fatal("want a non-zero exit when rules did not run")
	}
	var result struct {
		Status  string `json:"status"`
		Message string `json:"message"`
		Errors  []struct {
			Rule     string `json:"rule"`
			Kind     string `json:"kind"`
			EntityID string `json:"entity_id"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatalf("unmarshal %s: %v", buf.String(), err)
	}
	if result.Status != "error" || strings.Contains(result.Message, "passed") {
		t.Errorf("status %q, message %q: want an error that does not claim a pass", result.Status, result.Message)
	}
	got := map[string]string{}
	for _, e := range result.Errors {
		got[e.Rule] = e.Kind
		if e.Message == "" {
			t.Errorf("error of %q has no message", e.Rule)
		}
	}
	if got["broken"] != "script" || got["missing"] != "load" || len(result.Errors) != 2 {
		t.Errorf("errors = %+v, want a script error of broken and a load error of missing", result.Errors)
	}
}
