package validator_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/validation"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/visibility/visibilitytest"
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
// cites a source on its draft only, and POL-2 on both faces. POL-3's draft cites
// a missing source, which counts toward a `max:` on that face only.
func TestRelationConstraint_OutgoingCountsPerFace(t *testing.T) {
	v, meta := newFacedValidator(t, citesSchema, []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "draft"},
		{ID: "POL-1", Type: "policy", Face: "published"},
		{ID: "POL-2", Type: "policy", Face: "draft"},
		{ID: "POL-2", Type: "policy", Face: "published"},
		{ID: "POL-3", Type: "policy", Face: "draft"},
		{ID: "POL-3", Type: "policy", Face: "published"},
		{ID: "SRC-1", Type: "source"},
	}, []entity.RelationKey{
		{From: "POL-1", FromFace: "draft", Type: "cites", To: "SRC-1"},
		{From: "POL-2", FromFace: "draft", Type: "cites", To: "SRC-1"},
		{From: "POL-2", FromFace: "published", Type: "cites", To: "SRC-1"},
		{From: "POL-3", FromFace: "draft", Type: "cites", To: "SRC-9"},
		{From: "POL-1", Type: "owned", To: "SRC-1"},
	})
	cited := []string{"POL-1@draft", "POL-2@draft", "POL-2@published", "POL-3@draft"}
	for _, tc := range []struct {
		rule string
		want []string
	}{
		{"min-cites", []string{"POL-1@published", "POL-3@published"}},
		{"max-cites", cited},
		{"min-cites-per-entity", []string{"POL-1@published", "POL-3@published"}},
		{"max-cites-source", cited},
		{"min-owned", []string{"POL-2@draft", "POL-2@published", "POL-3@draft", "POL-3@published"}},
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

// sourceFaultGate answers every type but source, whose read gate is down.
type sourceFaultGate struct{}

func (sourceFaultGate) PermitsRead(_ context.Context, entityType, _ string) (bool, error) {
	if entityType == "source" {
		return false, errors.New("gate down")
	}
	return true, nil
}

func (g sourceFaultGate) ReadableFacesMany(
	ctx context.Context, entityType string, ids []string,
) (acl.FaceVerdicts, error) {
	permitted := make(map[string]bool, len(ids))
	for _, id := range ids {
		ok, err := g.PermitsRead(ctx, entityType, id)
		if err != nil {
			return acl.FaceVerdicts{}, err
		}
		permitted[id] = ok
	}
	return visibilitytest.IDVerdicts(permitted, nil)
}

// Through a gated reader, a failed gate makes a `max: 0` rule report that it
// was not checked. It must not pass, and must not name the entity whose edge
// met the failure or that edge's hidden far type.
func TestRelationConstraint_GateFaultReportsTheRuleOnce(t *testing.T) {
	meta, err := metamodel.Parse([]byte(citesSchema))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "draft"},
		{ID: "POL-2", Type: "policy", Face: "draft"},
		{ID: "SRC-1", Type: "source"},
	} {
		mustCreate(t, st, e)
	}
	edge := entity.RelationKey{From: "POL-1", FromFace: "draft", Type: "cites", To: "SRC-1"}
	if _, err = st.CreateRelation(t.Context(), edge, nil); err != nil {
		t.Fatalf("CreateRelation: %v", err)
	}
	policy, err := visibility.NewPolicyReader(sourceFaultGate{}, visibility.NopRedactor{}, st)
	if err != nil {
		t.Fatalf("NewPolicyReader: %v", err)
	}
	reader, err := visibility.NewScriptReader(policy, st, nil)
	if err != nil {
		t.Fatalf("NewScriptReader: %v", err)
	}
	world := store.TrivialScope()
	deps := lua.ReadDeps{VisibleReader: reader.WithWorld(visibility.WorldOf(world)), Meta: meta, World: world}
	picker := func(rows []*entity.Entity) []*entity.Entity { return rows }
	v := mustValidator(validator.New(st, meta, deps, binder(meta, st), picker))

	for _, rule := range []string{"max-cites", "min-cites"} {
		t.Run(rule, func(t *testing.T) {
			full, err := v.CheckRuleFull(t.Context(), ruleNamed(t, meta, rule))
			if err != nil {
				t.Fatalf("CheckRuleFull: %v", err)
			}
			want := validation.LoadError{RuleName: rule, Message: `relations "cites": relations could not be read`}
			if len(full.Violations) != 0 || !slices.Equal(full.LoadErrors, []validation.LoadError{want}) {
				t.Fatalf("violations = %+v, load errors = %+v, want only %+v", full.Violations, full.LoadErrors, want)
			}
		})
	}
}
