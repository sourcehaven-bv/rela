package mcp

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// TestAnalyzeValidations_NamesFaceAndJudgesEntityOnce pins BUG-8KDJRFP on
// MCP: a per-face finding carries its face, so two findings on one entity do
// not read as a duplicate, and a `per: entity` rule reports the entity once.
func TestAnalyzeValidations_NamesFaceAndJudgesEntityOnce(t *testing.T) {
	meta, err := metamodel.Parse([]byte(`version: "1.0"
entities:
  policy:
    label: Policy
    id_prefix: POL-
    faces:
      draft: {}
      published: {}
    properties:
      title: {type: string}
default_world: published
worlds:
  published:
    select: [published, draft]
    otherwise: default
validations:
  - name: per-face
    description: PERFACE needs a title
    entity_type: policy
    then: ["title!="]
  - name: per-entity
    description: PERENTITY needs a title
    entity_type: policy
    per: entity
    then: ["title!="]
`))
	if err != nil {
		t.Fatal(err)
	}
	st := memstore.New()
	for _, f := range []entity.Face{"draft", "published"} {
		if cerr := st.CreateEntity(context.Background(), &entity.Entity{ID: "POL-1", Type: "policy", Face: f}); cerr != nil {
			t.Fatal(cerr)
		}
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
	var out struct {
		Results []struct {
			Rule       string `json:"rule"`
			Violations []struct {
				EntityID string `json:"entity_id"`
				Face     string `json:"face"`
			} `json:"violations"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode %s: %v", text, err)
	}
	got := map[string][]string{}
	for _, r := range out.Results {
		for _, v := range r.Violations {
			got[r.Rule] = append(got[r.Rule], v.EntityID+"@"+v.Face)
		}
		slices.Sort(got[r.Rule])
	}
	if w := []string{"POL-1@draft", "POL-1@published"}; !slices.Equal(got["PERFACE needs a title"], w) {
		t.Errorf("per-face = %v, want %v", got["PERFACE needs a title"], w)
	}
	if w := []string{"POL-1@published"}; !slices.Equal(got["PERENTITY needs a title"], w) {
		t.Errorf("per-entity = %v, want %v", got["PERENTITY needs a title"], w)
	}
}
