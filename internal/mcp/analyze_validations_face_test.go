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

// TestAnalyzeValidations_PerEntityGated pins TKT-C9CCC13 on the gated MCP
// validator: a `per: entity` rule judges each family once, among the faces
// the principal may read, so a draft-only reader is shown the draft and never
// a family it cannot read.
func TestAnalyzeValidations_PerEntityGated(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		read []string
		want []string
	}{
		{"every face", everyFace, []string{"POL-1@draft", "POL-2@published"}},
		{"draft only", []string{"policy@draft", "control"}, []string{"POL-1@draft"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, ctx := facedGatedServer(t, tc.read)
			s.deps().Meta.Validations = []metamodel.ValidationRule{{
				Name: "policy-owner", Description: "A policy needs an owner",
				EntityType: "policy", Per: metamodel.PerEntity, Then: []string{"owner!="},
			}}
			res, err := s.handleAnalyze(ctx, makeToolRequest(map[string]any{"check": "validations"}))
			if err != nil || isErrorResult(res) {
				t.Fatalf("analyze validations: %v %v", err, res)
			}
			var out struct {
				Results []struct {
					Violations []struct {
						EntityID string `json:"entity_id"`
						Face     string `json:"face"`
					} `json:"violations"`
				} `json:"results"`
			}
			if err := json.Unmarshal([]byte(getResultText(t, res)), &out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			var got []string
			for _, r := range out.Results {
				for _, v := range r.Violations {
					got = append(got, v.EntityID+"@"+v.Face)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("violations = %v, want %v", got, tc.want)
			}
		})
	}
}
