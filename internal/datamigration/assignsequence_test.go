package datamigration

import (
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// sequenceMetas returns the schema before and after task gains a number.
func sequenceMetas() (from, to *metamodel.Metamodel) {
	from, to = metaV1(), metaV1()
	for _, m := range []*metamodel.Metamodel{from, to} {
		m.Entities["task"].Properties["made"] = metamodel.PropertyDef{Type: "date"}
	}
	to.Entities["task"].Properties["number"] = metamodel.PropertyDef{
		Type: "string", Unique: true,
		Sequence: &metamodel.SequenceDef{Format: "T/{year}/{number:3}", Reset: "year", TimeZone: "America/New_York"},
	}
	to.Entities["task"].Properties["tag"] = metamodel.PropertyDef{
		Type: "string", Computed: "'#' .. entity.number",
	}
	return from, to
}

func seedDated(t *testing.T, st store.Store, id string, props map[string]any) {
	t.Helper()
	if err := st.CreateEntity(t.Context(), &entity.Entity{ID: id, Type: "task", Properties: props}); err != nil {
		t.Fatal(err)
	}
}

func TestAssignSequence(t *testing.T) {
	for _, b := range readBackends() {
		t.Run(b.name, func(t *testing.T) {
			from, to := sequenceMetas()
			st := b.open(t)
			seedDated(t, st, "TSK-1", map[string]any{"made": "2026-03-01"})
			seedDated(t, st, "TSK-2", map[string]any{"made": "2025-06-01"})
			seedDated(t, st, "TSK-3", map[string]any{"made": "2026-01-01"})
			seedDated(t, st, "TSK-4", map[string]any{"made": "2026-01-01"})
			seedDated(t, st, "TSK-5", map[string]any{})
			seedDated(t, st, "TSK-6", map[string]any{"made": "2026-02-01", "number": "T/2026/010"})
			seedDated(t, st, "TSK-7", map[string]any{"made": "someday"})

			f := mustParse(t, testName("number"), mustFileYAML(t, from, to,
				"  - assign_sequence: {entity: task, property: number, date_property: made}\n"))
			r := newTestRunner(t, Deps{Store: st, Meta: to})

			dry, err := r.Run(t.Context(), []*File{f}, false)
			if err != nil {
				t.Fatalf("dry run: %v", err)
			}
			if got := dry.Files[0].Steps[0]; got.Affected != 4 || len(got.Notes) != 2 {
				t.Fatalf("dry run = %+v, want 4 rows and 2 notes", got)
			}
			if got := getEntity(t, st, "TSK-1").GetString("number"); got != "" {
				t.Fatalf("dry run wrote %q", got)
			}

			res, err := r.Run(t.Context(), []*File{f}, true)
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			if got := res.Files[0].Steps[0].Affected; got != 4 {
				t.Fatalf("affected = %d, want 4", got)
			}
			for id, want := range map[string]string{
				"TSK-2": "T/2025/001", "TSK-3": "T/2026/011", "TSK-4": "T/2026/012", "TSK-1": "T/2026/013",
				"TSK-6": "T/2026/010", "TSK-5": "", "TSK-7": "",
			} {
				if got := getEntity(t, st, id).GetString("number"); got != want {
					t.Errorf("%s = %q, want %q", id, got, want)
				}
			}
			if got := getEntity(t, st, "TSK-1").GetString("tag"); got != "#T/2026/013" {
				t.Errorf("computed tag = %q", got)
			}
			if p, ok := st.(store.SequenceProvider); ok {
				last, _, lastErr := p.Sequences().Last(t.Context(),
					store.SequenceKey{Type: "task", Property: "number", Period: "2026"})
				if lastErr != nil || last != 13 {
					t.Errorf("counter = %d, %v; want 13", last, lastErr)
				}
			}
			again, err := r.runSteps(t, f)
			if err != nil || again.Affected != 0 {
				t.Errorf("second run = %+v, %v; want nothing to do", again, err)
			}
		})
	}
}

// runSteps runs the first step of f again, as a re-run after a crash does.
func (r *Runner) runSteps(t *testing.T, f *File) (StepResult, error) {
	t.Helper()
	return f.Steps[0].Run(t.Context(), &Exec{Store: r.deps.Store, Apply: true, Computed: r.computed})
}

func TestAssignSequence_Validate(t *testing.T) {
	from, to := sequenceMetas()
	for name, tc := range map[string]struct{ step, want string }{
		"no date":      {"{entity: task, property: number}", "date_property is required"},
		"not a date":   {"{entity: task, property: number, date_property: title}", "not a date"},
		"no sequence":  {"{entity: task, property: title}", "has no sequence"},
		"unknown":      {"{entity: task, property: nope}", "not in the to-schema"},
		"no property":  {"{entity: task}", "required"},
		"unknown date": {"{entity: task, property: number, date_property: nope}", "not a date"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseFile(testName("number"), mustFileYAML(t, from, to, "  - assign_sequence: "+tc.step+"\n"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestGenerate_DraftsAssignSequence(t *testing.T) {
	from, to := sequenceMetas()
	draft := func(from, to *metamodel.Metamodel) string {
		t.Helper()
		d, err := Generate(metamodel.NewShapeProjection(from), metamodel.NewShapeProjection(to), "number tasks", testNow())
		if err != nil || d == nil {
			t.Fatalf("Generate: %v, %v", d, err)
		}
		return string(d.Content)
	}
	if got := draft(from, to); !strings.Contains(got,
		"\n  - assign_sequence: {entity: task, property: number, date_property: made}\n") {

		t.Errorf("draft lacks the step:\n%s", got)
	}
	for _, m := range []*metamodel.Metamodel{from, to} {
		for name, pd := range m.Entities["task"].Properties {
			if pd.Type == "date" || pd.Type == "datetime" {
				delete(m.Entities["task"].Properties, name)
			}
		}
	}
	if got := draft(from, to); !strings.Contains(got, "\n  # - assign_sequence: ") {
		t.Errorf("without a date the step must be a comment:\n%s", got)
	}
}

// TestGenerate_KeepsReplacedNumbers: a hand-kept number that becomes a
// sequence under another name is renamed first, so no record is renumbered.
func TestGenerate_KeepsReplacedNumbers(t *testing.T) {
	from, to := sequenceMetas()
	from.Entities["task"].Properties["old_number"] = metamodel.PropertyDef{Type: "string"}
	d, err := Generate(metamodel.NewShapeProjection(from), metamodel.NewShapeProjection(to), "number tasks", testNow())
	if err != nil {
		t.Fatal(err)
	}
	draft := string(d.Content)
	rename := strings.Index(draft, "\n  - rename_property: {entity: task, from: old_number, to: number}")
	assign := strings.Index(draft, "\n  - assign_sequence: ")
	recompute := strings.Index(draft, "\n  - recompute_computed: ")
	if rename < 0 || assign < rename || recompute < assign {
		t.Errorf("want rename, assign, recompute; got %d, %d, %d in:\n%s", rename, assign, recompute, draft)
	}
}

func TestRenameMovesSequenceCounters(t *testing.T) {
	backends := append([]backendCase{{"sqlitestore", openSQLiteStore}}, pgBackend()...)
	for _, b := range backends {
		t.Run(b.name, func(t *testing.T) {
			st := b.open(t)
			p, ok := st.(store.SequenceProvider)
			if !ok {
				t.Fatal("durable store must implement store.SequenceProvider")
			}
			key := store.SequenceKey{Type: "task", Property: "a"}
			if err := p.Sequences().Advance(t.Context(), key, 9); err != nil {
				t.Fatal(err)
			}
			last := func(typ, prop string) int64 {
				n, _, err := p.Sequences().Last(t.Context(), store.SequenceKey{Type: typ, Property: prop})
				if err != nil {
					t.Fatal(err)
				}
				return n
			}
			run := func(s Step, apply bool) {
				t.Helper()
				if _, err := s.Run(t.Context(), &Exec{Store: st, Apply: apply}); err != nil {
					t.Fatal(err)
				}
			}
			run(&renamePropertyStep{Entity: "task", From: "a", To: "b"}, false)
			if last("task", "a") != 9 || last("task", "b") != 0 {
				t.Error("a dry run moved the counter")
			}
			run(&renamePropertyStep{Entity: "task", From: "a", To: "b"}, true)
			run(&renameEntityTypeStep{From: "task", To: "job"}, true)
			if last("job", "b") != 9 || last("task", "b") != 0 {
				t.Error("the counter did not follow the renames")
			}
			run(&renameEntityTypeStep{From: "job", To: "gig", IDs: []string{}, split: true}, false)
			if last("gig", "b") != 0 {
				t.Error("a dry run of a split copied the counter")
			}
			run(&renameEntityTypeStep{From: "job", To: "gig", IDs: []string{}, split: true}, true)
			if last("gig", "b") != 9 || last("job", "b") != 9 {
				t.Error("a split without rows left to move did not copy the counter")
			}
		})
	}
}
