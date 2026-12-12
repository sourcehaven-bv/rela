package validator_test

import (
	"slices"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/tracer/tracertest"
	"github.com/Sourcehaven-BV/rela/internal/validator"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/worlds"
)

// procedureSchema mirrors the BUG-8KDJRFP report: a procedure with two faces,
// a default world that prefers the adopted one, and tasks linked by an
// identity-scoped relation.
const procedureSchema = `version: "1.0"
entities:
  procedure:
    label: Procedure
    id_prefix: PROC
    faces:
      concept: {}
      adopted: {}
    properties:
      title: {type: string}
  task:
    label: Task
    id_prefix: TASK
    properties:
      title: {type: string}
relations:
  covers:
    from: [task]
    to: [procedure]
    inverse: {id: covered_by}
default_world: current
worlds:
  current:
    select: [adopted, concept]
    otherwise: default
validations:
  - name: per-entity-related
    entity_type: procedure
    per: entity
    then_condition: "related(entity, 'covered_by', { type = 'task' })"
  - name: per-face-related
    entity_type: procedure
    then_condition: "related(entity, 'covered_by', { type = 'task' })"
  - name: per-face-not-related
    entity_type: procedure
    then_condition: "not related(entity, 'covered_by')"
  - name: per-entity-incoming
    entity_type: procedure
    per: entity
    relations:
      covers: {direction: incoming, min: 1}
  - name: per-entity-lua
    entity_type: procedure
    per: entity
    lua: |
      local rels = rela.get_relations({ to = entity.id, type = "covers" })
      if rels == nil or #rels == 0 then return { message = "no task" } end
      return nil
`

// newProcedureValidator seeds PROC-1 (both faces, a task), PROC-2 (both
// faces, none), PROC-3 (concept only, a task) and PROC-4 (adopted only,
// none), and builds a validator whose picker is the production recipe.
func newProcedureValidator(t *testing.T) (*validator.GenericValidator, *metamodel.Metamodel) {
	t.Helper()
	meta, err := metamodel.Parse([]byte(procedureSchema))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	compiled, err := worlds.Compile(meta)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "PROC-1", Type: "procedure", Face: "concept"},
		{ID: "PROC-1", Type: "procedure", Face: "adopted"},
		{ID: "PROC-2", Type: "procedure", Face: "concept"},
		{ID: "PROC-2", Type: "procedure", Face: "adopted"},
		{ID: "PROC-3", Type: "procedure", Face: "concept"},
		{ID: "PROC-4", Type: "procedure", Face: "adopted"},
		{ID: "TASK-1", Type: "task"},
		{ID: "TASK-2", Type: "task"},
	} {
		mustCreate(t, st, e)
	}
	for _, k := range []entity.RelationKey{
		{From: "TASK-1", Type: "covers", To: "PROC-1"},
		{From: "TASK-2", Type: "covers", To: "PROC-3"},
	} {
		if _, err := st.CreateRelation(t.Context(), k, &store.RelationData{}); err != nil {
			t.Fatalf("seed %v: %v", k, err)
		}
	}
	world := compiled.DefaultWorld()
	deps := lua.ReadDeps{
		VisibleReader: visibility.Unrestricted(st).WithWorld(visibility.WorldOf(world)),
		Tracer:        tracertest.Must(st, world),
		Meta:          meta,
		World:         world,
	}
	rows := func(rs []*entity.Entity) []*entity.Entity {
		return store.EntityRows(world, compiled.Families(), meta.ResolveAlias, rs)
	}
	return mustValidator(validator.New(st, meta, deps, binder(meta, st), rows)), meta
}

func ruleNamed(t *testing.T, meta *metamodel.Metamodel, name string) metamodel.ValidationRule {
	t.Helper()
	for _, r := range meta.Validations {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no rule %q", name)
	return metamodel.ValidationRule{}
}

// TestPerEntity_OneFindingPerEntity pins BUG-8KDJRFP: a rule about the
// entity's links reports each entity that lacks them once, on the face the
// default world serves (or the only face it has), and never one that has them.
func TestPerEntity_OneFindingPerEntity(t *testing.T) {
	v, meta := newProcedureValidator(t)
	want := []string{"PROC-2@adopted", "PROC-4@adopted"}
	for _, name := range []string{"per-entity-related", "per-entity-incoming", "per-entity-lua"} {
		t.Run(name, func(t *testing.T) {
			full, err := v.CheckRuleFull(t.Context(), ruleNamed(t, meta, name))
			if err != nil {
				t.Fatalf("CheckRuleFull: %v", err)
			}
			if len(full.LoadErrors)+len(full.ScriptErrors) > 0 {
				t.Fatalf("rule did not run: load %v, script %v", full.LoadErrors, full.ScriptErrors)
			}
			if got := violationRefs(full); !slices.Equal(got, want) {
				t.Fatalf("violations = %v, want %v", got, want)
			}
		})
	}
}

// TestPerFace_RelatedAnswersFacedRows pins the other half of BUG-8KDJRFP:
// related() on a faced type is answered on every face row, plain and negated,
// instead of skipping the type with a load error.
func TestPerFace_RelatedAnswersFacedRows(t *testing.T) {
	v, meta := newProcedureValidator(t)
	tests := []struct {
		rule string
		want []string
	}{
		{"per-face-related", []string{"PROC-2@adopted", "PROC-2@concept", "PROC-4@adopted"}},
		{"per-face-not-related", []string{"PROC-1@adopted", "PROC-1@concept", "PROC-3@concept"}},
	}
	for _, tc := range tests {
		t.Run(tc.rule, func(t *testing.T) {
			full, err := v.CheckRuleFull(t.Context(), ruleNamed(t, meta, tc.rule))
			if err != nil {
				t.Fatalf("CheckRuleFull: %v", err)
			}
			if len(full.LoadErrors) > 0 {
				t.Fatalf("rule did not run: %v", full.LoadErrors)
			}
			if got := violationRefs(full); !slices.Equal(got, tc.want) {
				t.Fatalf("violations = %v, want %v", got, tc.want)
			}
		})
	}
}

func violationRefs(full validator.RuleResult) []string {
	out := make([]string, 0, len(full.Violations))
	for _, v := range full.Violations {
		out = append(out, v.EntityID+"@"+v.Face)
	}
	slices.Sort(out)
	return out
}
