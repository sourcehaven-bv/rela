package validator_test

import (
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

const citesSchema = `
version: "1.0"
default_world: published
worlds:
  published:
    select: [published, draft]
    otherwise: exclude
entities:
  policy:
    label: Policy
    id_prefix: POL
    faces: {draft: {}, published: {}}
    properties: {title: {type: string}}
  source:
    label: Source
    id_prefix: SRC
    properties: {title: {type: string}}
relations:
  cites: {label: cites, from: [policy], to: [source], scope: content}
  owned: {label: owned, from: [policy], to: [source]}
validations:
  - name: min-cites
    entity_type: policy
    relations: {cites: {min: 1}}
  - name: max-cites
    entity_type: policy
    relations: {cites: {max: 0}}
  - name: min-cites-per-entity
    entity_type: policy
    per: entity
    relations: {cites: {min: 1}}
  - name: max-cites-source
    entity_type: policy
    relations: {cites: {target_type: source, max: 0}}
  - name: min-owned
    entity_type: policy
    relations: {owned: {min: 1}}
`

// An outgoing `relations:` constraint counts the judged row's edges: POL-1
// cites a source on its draft only, and POL-2 on both faces.
func TestRelationConstraint_OutgoingCountsPerFace(t *testing.T) {
	v, meta := newFacedValidator(t, citesSchema, []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "draft"},
		{ID: "POL-1", Type: "policy", Face: "published"},
		{ID: "POL-2", Type: "policy", Face: "draft"},
		{ID: "POL-2", Type: "policy", Face: "published"},
		{ID: "SRC-1", Type: "source"},
	}, []entity.RelationKey{
		{From: "POL-1", FromFace: "draft", Type: "cites", To: "SRC-1"},
		{From: "POL-2", FromFace: "draft", Type: "cites", To: "SRC-1"},
		{From: "POL-2", FromFace: "published", Type: "cites", To: "SRC-1"},
		{From: "POL-1", Type: "owned", To: "SRC-1"},
	})
	cited := []string{"POL-1@draft", "POL-2@draft", "POL-2@published"}
	for _, tc := range []struct {
		rule string
		want []string
	}{
		{"min-cites", []string{"POL-1@published"}},
		{"max-cites", cited},
		{"min-cites-per-entity", []string{"POL-1@published"}},
		{"max-cites-source", cited},
		{"min-owned", []string{"POL-2@draft", "POL-2@published"}},
	} {
		t.Run(tc.rule, func(t *testing.T) {
			full, err := v.CheckRuleFull(t.Context(), ruleNamed(t, meta, tc.rule))
			if err != nil {
				t.Fatalf("CheckRuleFull: %v", err)
			}
			if full.HasErrors() {
				t.Fatalf("rule did not run: %+v", full.RuleFailures)
			}
			if got := violationRefs(full); !slices.Equal(got, tc.want) {
				t.Fatalf("violations = %v, want %v", got, tc.want)
			}
		})
	}
}
