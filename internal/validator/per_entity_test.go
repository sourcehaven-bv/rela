package validator_test

import (
	"slices"
	"strings"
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
	return newFacedValidator(t, procedureSchema, []*entity.Entity{
		{ID: "PROC-1", Type: "procedure", Face: "concept"},
		{ID: "PROC-1", Type: "procedure", Face: "adopted"},
		{ID: "PROC-2", Type: "procedure", Face: "concept"},
		{ID: "PROC-2", Type: "procedure", Face: "adopted"},
		{ID: "PROC-3", Type: "procedure", Face: "concept"},
		{ID: "PROC-4", Type: "procedure", Face: "adopted"},
		{ID: "TASK-1", Type: "task"},
		{ID: "TASK-2", Type: "task"},
	}, []entity.RelationKey{
		{From: "TASK-1", Type: "covers", To: "PROC-1"},
		{From: "TASK-2", Type: "covers", To: "PROC-3"},
	})
}

// newFacedValidator parses schema, seeds rows and edges, and builds a
// validator whose picker is [validator.NewEntityRowPicker] over the schema's
// compiled worlds.
func newFacedValidator(
	t *testing.T, schema string, rows []*entity.Entity, edges []entity.RelationKey,
) (*validator.GenericValidator, *metamodel.Metamodel) {
	t.Helper()
	meta, err := metamodel.Parse([]byte(schema))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	compiled, err := worlds.Compile(meta)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	st := memstore.New()
	for _, e := range rows {
		mustCreate(t, st, e)
	}
	for _, k := range edges {
		if _, rerr := st.CreateRelation(t.Context(), k, &store.RelationData{}); rerr != nil {
			t.Fatalf("seed %v: %v", k, rerr)
		}
	}
	world := compiled.DefaultWorld()
	deps := lua.ReadDeps{
		VisibleReader: visibility.Unrestricted(st).WithWorld(visibility.WorldOf(world)),
		Tracer:        tracertest.Must(st, world),
		Meta:          meta,
		World:         world,
	}
	picker, err := validator.NewEntityRowPicker(meta, world, compiled.Families())
	if err != nil {
		t.Fatalf("NewEntityRowPicker: %v", err)
	}
	return mustValidator(validator.New(st, meta, deps, binder(meta, st), picker)), meta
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

// policySchema has a faced type the default world does not scope, so the
// picker falls back to the families scope.
const policySchema = `version: "1.0"
entities:
  procedure:
    label: Procedure
    id_prefix: PROC
    faces:
      concept: {}
      adopted: {}
    properties:
      title: {type: string}
  policy:
    label: Policy
    id_prefix: POL
    faces:
      draft: {}
      published: {}
    properties:
      owner: {type: string}
default_world: current
worlds:
  current:
    select: [adopted, concept]
    otherwise: default
validations:
  - name: policy-owner
    entity_type: policy
    per: entity
    then: ["owner!="]
`

// TestPerEntity_FallbackToFamilies pins TKT-C9CCC13: a faced type the
// default world does not scope is judged once, on its first declared face.
func TestPerEntity_FallbackToFamilies(t *testing.T) {
	t.Parallel()
	v, meta := newFacedValidator(t, policySchema, []*entity.Entity{
		{ID: "POL-1", Type: "policy", Face: "draft"},
		{ID: "POL-1", Type: "policy", Face: "published"},
		{ID: "POL-3", Type: "policy", Face: "published"},
	}, nil)
	full, err := v.CheckRuleFull(t.Context(), ruleNamed(t, meta, "policy-owner"))
	if err != nil {
		t.Fatalf("CheckRuleFull: %v", err)
	}
	want := []string{"POL-1@draft", "POL-3@published"}
	if got := violationRefs(full); !slices.Equal(got, want) {
		t.Fatalf("violations = %v, want %v", got, want)
	}
}

// TestPerEntity_LockedPrimeJudgesReadableFace: a locked (encrypted) row is
// never judged, so a family whose default-world face is locked is judged on
// a face whose properties can be read (TKT-C9CCC13).
func TestPerEntity_LockedPrimeJudgesReadableFace(t *testing.T) {
	t.Parallel()
	v, meta := newFacedValidator(t, procedureSchema, []*entity.Entity{
		{ID: "PROC-1", Type: "procedure", Face: "concept"},
		{ID: "PROC-1", Type: "procedure", Face: "adopted", Inaccessible: []entity.InaccessibleField{{Name: "title"}}},
		{ID: "PROC-2", Type: "procedure", Face: "adopted", Inaccessible: []entity.InaccessibleField{{Name: "title"}}},
	}, nil)
	full, err := v.CheckRuleFull(t.Context(), ruleNamed(t, meta, "per-entity-related"))
	if err != nil {
		t.Fatalf("CheckRuleFull: %v", err)
	}
	if got, want := violationRefs(full), []string{"PROC-1@concept"}; !slices.Equal(got, want) {
		t.Fatalf("violations = %v, want %v", got, want)
	}
	errs := full.Errors("per-entity-related")
	var unread []string
	for _, e := range errs {
		if e.Kind == validator.ErrorKindNotChecked {
			unread = append(unread, e.EntityID)
		}
	}
	slices.Sort(unread)
	if want := []string{"PROC-1@adopted", "PROC-2@adopted"}; !slices.Equal(unread, want) {
		t.Fatalf("not-checked rows = %v, want %v", unread, want)
	}
}

func TestNewEntityRowPicker(t *testing.T) {
	t.Parallel()
	faced, err := metamodel.Parse([]byte(policySchema))
	if err != nil {
		t.Fatal(err)
	}
	faceless, err := metamodel.Parse([]byte(`version: "1.0"
entities:
  task:
    label: Task
    id_prefix: TASK
    properties:
      title: {type: string}
`))
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := worlds.Compile(faced)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name            string
		meta            *metamodel.Metamodel
		world, families store.WorldScope
		wantErr         string
	}{
		{"faced schema, compiled scopes", faced, compiled.DefaultWorld(), compiled.Families(), ""},
		{"faceless schema, trivial scopes", faceless, store.TrivialScope(), store.TrivialScope(), ""},
		{"faced schema, trivial families", faced, compiled.DefaultWorld(), store.TrivialScope(), `faced type "policy"`},
		{"unset families", faced, compiled.DefaultWorld(), store.WorldScope{}, "scopes are required"},
		{"unset world", faced, store.WorldScope{}, compiled.Families(), "scopes are required"},
		{"nil meta", nil, store.TrivialScope(), store.TrivialScope(), "metamodel is required"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := validator.NewEntityRowPicker(tc.meta, tc.world, tc.families)
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, tc.wantErr)
			}
		})
	}
}
