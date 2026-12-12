package cli

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	relaerrors "github.com/Sourcehaven-BV/rela/internal/errors"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/output"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// perEntitySchema is the BUG-8KDJRFP reproduction: procedures with a draft
// and an adopted face, a default world preferring adopted, and rules about
// the tasks that cover a procedure.
const perEntitySchema = `version: "1.0"
entities:
  procedure:
    label: Procedure
    id_prefix: PROC-
    display_property: title
    faces:
      concept: {}
      adopted: {}
    properties:
      title: {type: string}
  task:
    label: Task
    id_prefix: TASK-
    display_property: title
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
  - name: lua-has-task
    description: LUA has a task
    entity_type: procedure
    per: entity
    lua: |
      local rels = rela.get_relations({ to = entity.id, type = "covers" })
      if rels == nil or #rels == 0 then return { message = "no task" } end
      return nil
  - name: rel-has-task
    description: REL has a task
    entity_type: procedure
    per: entity
    relations:
      covers: {direction: incoming, min: 1}
  - name: related-has-task
    description: RELATED has a task
    entity_type: procedure
    per: entity
    then_condition: "related(entity, 'covered_by')"
  - name: per-face-has-task
    description: PERFACE has a task
    entity_type: procedure
    then_condition: "related(entity, 'covered_by')"
`

func perEntityBundles(t *testing.T) *cliBundles {
	t.Helper()
	meta, err := metamodel.Parse([]byte(perEntitySchema))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	ss := newStoreSeeder(meta)
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		{ID: "PROC-1", Type: "procedure", Face: "concept", Properties: map[string]any{"title": "P1"}},
		{ID: "PROC-1", Type: "procedure", Face: "adopted", Properties: map[string]any{"title": "P1"}},
		{ID: "PROC-2", Type: "procedure", Face: "concept", Properties: map[string]any{"title": "P2"}},
		{ID: "PROC-2", Type: "procedure", Face: "adopted", Properties: map[string]any{"title": "P2"}},
		{ID: "PROC-3", Type: "procedure", Face: "concept", Properties: map[string]any{"title": "P3"}},
		{ID: "PROC-4", Type: "procedure", Face: "adopted", Properties: map[string]any{"title": "P4"}},
		{ID: "TASK-1", Type: "task", Properties: map[string]any{"title": "T1"}},
		{ID: "TASK-2", Type: "task", Properties: map[string]any{"title": "T2"}},
	} {
		if err := ss.s.CreateEntity(ctx, e); err != nil {
			t.Fatalf("seed %s@%s: %v", e.ID, e.Face, err)
		}
	}
	for _, k := range []entity.RelationKey{
		{From: "TASK-1", Type: "covers", To: "PROC-1"},
		{From: "TASK-2", Type: "covers", To: "PROC-3"},
	} {
		if _, err := ss.s.CreateRelation(ctx, k, &store.RelationData{}); err != nil {
			t.Fatal(err)
		}
	}
	return ss.build(t)
}

// TestAnalyzePerEntity_Validations is the BUG-8KDJRFP acceptance test: a
// procedure is flagged once, and only when it has no task; a per-face rule
// names the face of every row it flags.
func TestAnalyzePerEntity_Validations(t *testing.T) {
	b := perEntityBundles(t)
	buf := withOutput(t, output.FormatJSON)
	err := (&AnalyzeValidationsCmd{}).Run(context.Background(), b.read, b.analysis)
	var exitErr *relaerrors.ExitError
	if err != nil && !stderrors.As(err, &exitErr) {
		t.Fatalf("run: %v", err)
	}
	var res struct {
		Details []struct {
			RuleName string
			EntityID string
			Face     string
		} `json:"details"`
		Errors []any `json:"errors"`
	}
	if err := json.Unmarshal(buf.Bytes(), &res); err != nil {
		t.Fatalf("decode %s: %v", buf, err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("rules did not run: %v", res.Errors)
	}
	got := map[string][]string{}
	for _, d := range res.Details {
		got[d.RuleName] = append(got[d.RuleName], d.EntityID+"@"+d.Face)
	}
	once := []string{"PROC-2@adopted", "PROC-4@adopted"}
	want := map[string][]string{
		"lua-has-task":      once,
		"rel-has-task":      once,
		"related-has-task":  once,
		"per-face-has-task": {"PROC-2@adopted", "PROC-2@concept", "PROC-4@adopted"},
	}
	for rule, w := range want {
		g := got[rule]
		slices.Sort(g)
		if !slices.Equal(g, w) {
			t.Errorf("%s: violations = %v, want %v", rule, g, w)
		}
	}
}

// TestAnalyzePerEntity_TextNamesFace: the text output names the face, so two
// findings on one entity no longer read as a duplicate.
func TestAnalyzePerEntity_TextNamesFace(t *testing.T) {
	b := perEntityBundles(t)
	buf := withOutput(t, output.FormatTable)
	_ = (&AnalyzeValidationsCmd{}).Run(context.Background(), b.read, b.analysis)
	for _, w := range []string{"PROC-2@concept: P2", "PROC-2@adopted: P2", "PROC-4@adopted: P4"} {
		if !strings.Contains(buf.String(), w) {
			t.Errorf("output lacks %q:\n%s", w, buf)
		}
	}
}

// TestAnalyzePerEntity_SchemaCountsEntities: a faced type counts one per
// entity, not zero and not one per face.
func TestAnalyzePerEntity_SchemaCountsEntities(t *testing.T) {
	b := perEntityBundles(t)
	buf := withOutput(t, output.FormatTable)
	if err := (&AnalyzeSchemaCmd{Threshold: 10}).Run(b.read); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !strings.Contains(buf.String(), "procedure (4 instances)") {
		t.Errorf("output lacks the procedure count of 4:\n%s", buf)
	}
}
