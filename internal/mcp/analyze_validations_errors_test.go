package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestAnalyzeValidations_ReportsRulesThatDidNotRun pins BUG-7I1NIQ3: a rule
// that did not run is listed under errors, and the tool never answers that
// every rule passed.
func TestAnalyzeValidations_ReportsRulesThatDidNotRun(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Label: "Ticket", IDPrefix: "TKT-", Properties: map[string]metamodel.PropertyDef{}},
		},
		Validations: []metamodel.ValidationRule{
			{Name: "broken", EntityType: "ticket", Lua: `if oops invalid`},
		},
	}
	st := memstore.New()
	if err := st.CreateEntity(context.Background(), &entity.Entity{ID: "TKT-1", Type: "ticket"}); err != nil {
		t.Fatal(err)
	}
	srv, err := NewServer(newTestDeps(t, meta, st), "test",
		WithPrincipal(principal.Principal{User: "tester", Tool: principal.ToolMCP}))
	if err != nil {
		t.Fatal(err)
	}

	text, isError := callTool(t, srv, "analyze", `{"check":"validations"}`)
	if isError {
		t.Fatalf("analyze validations: %s", text)
	}
	if strings.Contains(text, "passed") {
		t.Fatalf("a rule that did not run must not read as a pass: %s", text)
	}
	var out struct {
		Errors []struct {
			Rule     string `json:"rule"`
			Kind     string `json:"kind"`
			EntityID string `json:"entity_id"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}
	if len(out.Errors) != 1 {
		t.Fatalf("errors = %+v, want one", out.Errors)
	}
	if e := out.Errors[0]; e.Rule != "broken" || e.Kind != "script" || e.EntityID != "TKT-1" || e.Message == "" {
		t.Errorf("error = %+v, want a script error of broken on TKT-1", e)
	}
}
