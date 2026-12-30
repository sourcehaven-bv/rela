package validation

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/store"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/tracer/tracertest"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
)

// relationWorkspace builds a memstore with a ticket + review-checklist
// schema (plus the given rule) and the supplied entities/relations,
// returning read deps wired to it.
func relationWorkspace(
	t *testing.T, rule metamodel.ValidationRule, entities []*entity.Entity, rels [][3]string,
) lua.ReadDeps {
	t.Helper()
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{
				"status": {Type: "string"},
			}},
			"review-checklist": {Properties: map[string]metamodel.PropertyDef{
				"status": {Type: "string"},
			}},
			"review-response": {Properties: map[string]metamodel.PropertyDef{
				"status":   {Type: "string"},
				"severity": {Type: "string"},
			}},
		},
		Validations: []metamodel.ValidationRule{rule},
	}
	st := memstore.New()
	ctx := context.Background()
	for _, e := range entities {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatalf("create entity %s: %v", e.ID, err)
		}
	}
	for _, r := range rels {
		if _, err := st.CreateRelation(ctx, entity.RelationKey{From: r[0], Type: r[1], To: r[2]}, nil); err != nil {
			t.Fatalf("create relation %v: %v", r, err)
		}
	}
	return lua.ReadDeps{VisibleReader: visibility.Unrestricted(st).WithWorld(visibility.WorldOf(store.TrivialScope())), Tracer: tracertest.Must(st, store.TrivialScope()), Meta: meta, World: store.TrivialScope()}
}

// newWithGraph builds a Service wired exactly as production does: the same
// reader backs both rule evaluation and the relation gate. Tests that assert
// counting behavior must go through this, not bare New — a Service with no
// graph reports every `relations:` constraint as unevaluable, which is a
// different (and separately tested) code path.
func newWithGraph(t *testing.T, deps lua.ReadDeps, rels [][3]string) *Service {
	t.Helper()
	return New(deps.Meta, deps).WithGraph(testGraph{deps: deps, rels: rels})
}

// testGraph is a minimal [Graph] over the test's reader. It deliberately does
// NOT reuse internal/validationgraph: that package imports this one, so the
// production adapter is unreachable from an internal test here. Keeping the
// two independent also means a bug in the adapter cannot mask itself by
// being both the code under test and the test's own fixture — the adapter has
// its own tests in its own package.
type testGraph struct {
	deps lua.ReadDeps
	rels [][3]string
}

func (g testGraph) RelatedEntities(
	ctx context.Context, subject entity.Ref, relType string, dir Direction, resolveFar bool,
) ([]Related, error) {
	if dir != DirectionOutgoing {
		return nil, errors.New("testGraph: only outgoing is wired")
	}
	var out []Related
	for _, rel := range g.rels {
		if rel[0] != subject.ID || rel[1] != relType {
			continue
		}
		if !resolveFar {
			out = append(out, Related{ID: rel[2]})
			continue
		}
		e, gErr := g.deps.VisibleReader.GetAddress(ctx, rel[2])
		if gErr != nil || e == nil {
			out = append(out, Related{ID: rel[2]})
			continue
		}
		out = append(out, Related{ID: e.ID, Type: e.Type, Properties: e.Properties, Resolved: true})
	}
	return out, nil
}

func tkt(status string) *entity.Entity {
	return &entity.Entity{ID: "TKT-1", Type: "ticket", Properties: map[string]any{"status": status}}
}

func TestRelationConstraint_Min(t *testing.T) {
	rule := metamodel.ValidationRule{
		Name:        "done-needs-review",
		Description: "done ticket needs a completed review checklist",
		EntityType:  "ticket",
		When:        []string{"status=done"},
		Relations: map[string]metamodel.RelationConstraint{
			"has-review": {Where: []string{"status=done"}, Min: new(1)},
		},
		Severity: "error",
	}

	tests := []struct {
		name     string
		entities []*entity.Entity
		rels     [][3]string
		wantViol bool
	}{
		{
			name:     "no review checklist at all -> violation",
			entities: []*entity.Entity{tkt("done")},
			wantViol: true,
		},
		{
			name: "review checklist not done -> violation",
			entities: []*entity.Entity{
				tkt("done"),
				{ID: "REV-1", Type: "review-checklist", Properties: map[string]any{"status": "in-progress"}},
			},
			rels:     [][3]string{{"TKT-1", "has-review", "REV-1"}},
			wantViol: true,
		},
		{
			name: "review checklist done -> satisfied",
			entities: []*entity.Entity{
				tkt("done"),
				{ID: "REV-1", Type: "review-checklist", Properties: map[string]any{"status": "done"}},
			},
			rels:     [][3]string{{"TKT-1", "has-review", "REV-1"}},
			wantViol: false,
		},
		{
			name:     "when does not match (not done) -> rule skipped",
			entities: []*entity.Entity{tkt("ready")},
			wantViol: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deps := relationWorkspace(t, rule, tc.entities, tc.rels)
			svc := newWithGraph(t, deps, tc.rels)
			res := svc.Check(context.Background(), tc.entities, nil)
			gotViol := len(res.Violations) > 0
			if gotViol != tc.wantViol {
				t.Fatalf("wantViol=%v got=%v (%d violations)", tc.wantViol, gotViol, len(res.Violations))
			}
			if tc.wantViol && res.Violations[0].Severity != "error" {
				t.Errorf("severity = %q, want error", res.Violations[0].Severity)
			}
		})
	}
}

func TestRelationConstraint_Max(t *testing.T) {
	rule := metamodel.ValidationRule{
		Name:        "no-open-critical",
		Description: "done ticket cannot have open critical review responses",
		EntityType:  "ticket",
		When:        []string{"status=done"},
		Relations: map[string]metamodel.RelationConstraint{
			"has-review-response": {
				Where: []string{"status=open", "severity=critical"},
				Max:   new(0),
			},
		},
		Severity: "error",
	}
	rr := func(id, status, sev string) *entity.Entity {
		return &entity.Entity{ID: id, Type: "review-response",
			Properties: map[string]any{"status": status, "severity": sev}}
	}

	tests := []struct {
		name     string
		entities []*entity.Entity
		rels     [][3]string
		wantViol bool
	}{
		{
			name:     "no responses -> satisfied",
			entities: []*entity.Entity{tkt("done")},
			wantViol: false,
		},
		{
			name: "open critical response -> violation",
			entities: []*entity.Entity{
				tkt("done"),
				rr("RR-1", "open", "critical"),
			},
			rels:     [][3]string{{"TKT-1", "has-review-response", "RR-1"}},
			wantViol: true,
		},
		{
			name: "addressed critical response -> satisfied (where filters it out)",
			entities: []*entity.Entity{
				tkt("done"),
				rr("RR-1", "addressed", "critical"),
			},
			rels:     [][3]string{{"TKT-1", "has-review-response", "RR-1"}},
			wantViol: false,
		},
		{
			name: "open minor response -> satisfied (severity mismatch)",
			entities: []*entity.Entity{
				tkt("done"),
				rr("RR-1", "open", "minor"),
			},
			rels:     [][3]string{{"TKT-1", "has-review-response", "RR-1"}},
			wantViol: false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			deps := relationWorkspace(t, rule, tc.entities, tc.rels)
			svc := newWithGraph(t, deps, tc.rels)
			res := svc.Check(context.Background(), tc.entities, nil)
			gotViol := len(res.Violations) > 0
			if gotViol != tc.wantViol {
				t.Fatalf("wantViol=%v got=%v (%d violations)", tc.wantViol, gotViol, len(res.Violations))
			}
		})
	}
}

// TestRelationConstraint_NoReader verifies that a missing reader is
// REPORTED rather than silently satisfying the gate. A wiring error must
// not read as "this entity passed its workflow gates".
func TestRelationConstraint_NoReader(t *testing.T) {
	meta := &metamodel.Metamodel{
		Entities: map[string]metamodel.EntityDef{
			"ticket": {Properties: map[string]metamodel.PropertyDef{"status": {Type: "string"}}},
		},
		Validations: []metamodel.ValidationRule{{
			Name:       "needs-review",
			EntityType: "ticket",
			When:       []string{"status=done"},
			Relations: map[string]metamodel.RelationConstraint{
				"has-review": {Min: new(1)},
			},
			Severity: "error",
		}},
	}
	svc := New(meta, lua.ReadDeps{World: store.TrivialScope()}) // no VisibleReader
	res := svc.Check(context.Background(), []*entity.Entity{tkt("done")}, nil)
	if len(res.LoadErrors) == 0 {
		t.Fatal("a missing reader must be reported as a LoadError, not silently pass the gate")
	}
	if len(res.Violations) != 0 {
		t.Errorf("expected no violations (the check could not run), got %d", len(res.Violations))
	}
}

// TestRelationConstraint_UnevaluableTargetFailsClosed pins the polarity of
// the error path. A target that cannot be evaluated — here because the
// `where` filter names a property the target type does not declare, which
// filter.MatchAll reports as a hard error — must NOT be silently dropped
// from the count when Max is set.
//
// Dropping it is how a `max: 0` gate ("a done ticket must have no open
// critical review-responses") silently becomes "always satisfied": the
// count stays at 0 precisely because the targets could not be checked.
// A min gate is conservative when it undercounts, a max gate is not, so
// an unevaluable target counts against Max and never toward Min.
func TestRelationConstraint_UnevaluableTargetFailsClosed(t *testing.T) {
	rule := metamodel.ValidationRule{
		Name:        "no-open-critical",
		Description: "done ticket cannot have open critical review responses",
		EntityType:  "ticket",
		When:        []string{"status=done"},
		Relations: map[string]metamodel.RelationConstraint{
			// `nonexistent` is not declared on review-response, so
			// filter.MatchAll returns an error for every target.
			"has-review-response": {Where: []string{"nonexistent=open"}, Max: new(0)},
		},
		Severity: "error",
	}
	entities := []*entity.Entity{
		tkt("done"),
		{ID: "RR-1", Type: "review-response",
			Properties: map[string]any{"status": "open", "severity": "critical"}},
	}
	edges := [][3]string{{"TKT-1", "has-review-response", "RR-1"}}
	deps := relationWorkspace(t, rule, entities, edges)
	svc := newWithGraph(t, deps, edges)
	res := svc.Check(context.Background(), entities, nil)
	if len(res.Violations) == 0 {
		t.Fatal("max gate silently passed on an unevaluable target; it must fail closed")
	}
}

// TestRelationConstraint_Boundaries pins the bounds as INCLUSIVE: a count
// exactly equal to min (or to max) satisfies the constraint. Off-by-one
// here would silently re-scope every migrated workflow gate.
func TestRelationConstraint_Boundaries(t *testing.T) {
	rev := func(id string) *entity.Entity {
		return &entity.Entity{ID: id, Type: "review-checklist",
			Properties: map[string]any{"status": "done"}}
	}

	tests := []struct {
		name     string
		c        metamodel.RelationConstraint
		nRels    int
		wantViol bool
	}{
		{name: "count equals min -> satisfied", c: metamodel.RelationConstraint{Min: new(2)}, nRels: 2},
		{name: "count below min -> violation", c: metamodel.RelationConstraint{Min: new(2)}, nRels: 1, wantViol: true},
		{name: "count above min -> satisfied", c: metamodel.RelationConstraint{Min: new(2)}, nRels: 3},
		{name: "count equals max -> satisfied", c: metamodel.RelationConstraint{Max: new(2)}, nRels: 2},
		{name: "count above max -> violation", c: metamodel.RelationConstraint{Max: new(2)}, nRels: 3, wantViol: true},
		{name: "min and max both set, inside range", c: metamodel.RelationConstraint{Min: new(1), Max: new(2)}, nRels: 2},
		{name: "min and max both set, below range",
			c: metamodel.RelationConstraint{Min: new(1), Max: new(2)}, nRels: 0, wantViol: true},
		{name: "min and max both set, above range",
			c: metamodel.RelationConstraint{Min: new(1), Max: new(2)}, nRels: 3, wantViol: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rule := metamodel.ValidationRule{
				Name:        "bounds",
				Description: "bounds check",
				EntityType:  "ticket",
				When:        []string{"status=done"},
				Relations:   map[string]metamodel.RelationConstraint{"has-review": tc.c},
				Severity:    "error",
			}
			entities := []*entity.Entity{tkt("done")}
			var rels [][3]string
			for i := range tc.nRels {
				id := "REV-" + strconv.Itoa(i)
				entities = append(entities, rev(id))
				rels = append(rels, [3]string{"TKT-1", "has-review", id})
			}
			deps := relationWorkspace(t, rule, entities, rels)
			res := newWithGraph(t, deps, rels).Check(context.Background(), entities, nil)
			if gotViol := len(res.Violations) > 0; gotViol != tc.wantViol {
				t.Fatalf("wantViol=%v got=%v (%d relations, %d violations)",
					tc.wantViol, gotViol, tc.nRels, len(res.Violations))
			}
		})
	}
}

// TestRelationConstraint_MalformedWhereReported is the regression guard for
// the silent-skip class this ticket exists to eliminate: an unparseable
// `where:` must be reported as a LoadError, not quietly counted as zero
// (which would make a max gate pass forever).
func TestRelationConstraint_MalformedWhereReported(t *testing.T) {
	rule := metamodel.ValidationRule{
		Name:        "bad-where",
		Description: "malformed where",
		EntityType:  "ticket",
		When:        []string{"status=done"},
		Relations: map[string]metamodel.RelationConstraint{
			"has-review": {Where: []string{"not a filter at all"}, Max: new(0)},
		},
		Severity: "error",
	}
	entities := []*entity.Entity{tkt("done")}
	deps := relationWorkspace(t, rule, entities, nil)
	res := newWithGraph(t, deps, nil).Check(context.Background(), entities, nil)
	if len(res.LoadErrors) == 0 {
		t.Fatal("a malformed where filter must be reported as a LoadError")
	}
}

// faultingGraph violates nothing for TKT-1 and cannot read TKT-2's relations.
type faultingGraph struct{}

func (faultingGraph) RelatedEntities(
	_ context.Context, subject entity.Ref, _ string, _ Direction, _ bool,
) ([]Related, error) {
	if subject.ID == "TKT-2" {
		return nil, errors.New(`row gate left "secret" unanswered`)
	}
	return nil, nil
}

// A failed relation read is reported once for the rule. It names no entity and
// no cause, and TKT-1's own finding is dropped: its presence next to a missing
// one for TKT-2 would show which entity has an edge to a hidden row.
func TestRelationConstraint_ReadFaultNamesNoEntity(t *testing.T) {
	rule := metamodel.ValidationRule{
		Name: "needs-review", EntityType: "ticket", Severity: "error",
		Relations: map[string]metamodel.RelationConstraint{"has-review": {Min: new(1)}},
	}
	meta := &metamodel.Metamodel{
		Entities:    map[string]metamodel.EntityDef{"ticket": {Label: "Ticket"}},
		Validations: []metamodel.ValidationRule{rule},
	}
	rows := []*entity.Entity{
		{ID: "TKT-1", Type: "ticket"}, {ID: "TKT-2", Type: "ticket"}, {ID: "TKT-3", Type: "ticket"},
	}
	got := New(meta, lua.ReadDeps{Meta: meta}).WithGraph(faultingGraph{}).CheckRule(t.Context(), rule, rows, nil)
	if len(got.Violations) != 0 {
		t.Errorf("violations = %+v, want none", got.Violations)
	}
	want := LoadError{RuleName: "needs-review", Message: `relations "has-review": relations could not be read`}
	if len(got.LoadErrors) != 1 || got.LoadErrors[0] != want {
		t.Errorf("load errors = %+v, want only %+v", got.LoadErrors, want)
	}
}

// TestRelationConstraint_UnevaluableTargetNeverHelpsMin pins that a target the
// `where` cannot be evaluated on does not satisfy `min:`, with or without a
// `max:` on the same constraint.
func TestRelationConstraint_UnevaluableTargetNeverHelpsMin(t *testing.T) {
	for name, c := range map[string]metamodel.RelationConstraint{
		"min":         {Where: []string{"nonexistent=open"}, Min: new(1)},
		"min and max": {Where: []string{"nonexistent=open"}, Min: new(1), Max: new(9)},
	} {
		t.Run(name, func(t *testing.T) {
			rule := metamodel.ValidationRule{Name: "r", Description: "needs one", EntityType: "ticket",
				Relations: map[string]metamodel.RelationConstraint{"has-review-response": c}}
			entities := []*entity.Entity{tkt("done"), {ID: "RR-1", Type: "review-response",
				Properties: map[string]any{"status": "open"}}}
			edges := [][3]string{{"TKT-1", "has-review-response", "RR-1"}}
			svc := newWithGraph(t, relationWorkspace(t, rule, entities, edges), edges)
			if res := svc.Check(context.Background(), entities, nil); len(res.Violations) != 1 {
				t.Fatalf("violations = %+v, want one", res.Violations)
			}
		})
	}
}

// TestRelationConstraint_WhereOnTypedValues pins which edges a `where` clause
// counts on numbers stored as typed values, as text, as a list and malformed.
// want is what `max: 0` reports: each edge that matches or cannot be judged.
// wantMin is what `min: 1` reports: 1 unless the edge surely matches.
func TestRelationConstraint_WhereOnTypedValues(t *testing.T) {
	for _, tc := range []struct {
		name  string
		where []string
		props map[string]any

		want, wantMin int
	}{
		{"typed list element", []string{"scores=5"}, map[string]any{"scores": []any{5}}, 1, 0},
		{"text list element", []string{"scores=5"}, map[string]any{"scores": []any{"5"}}, 1, 0},
		{"other list element", []string{"scores=5"}, map[string]any{"scores": []any{6}}, 0, 1},
		{"malformed list element", []string{"scores=5"}, map[string]any{"scores": []any{"x"}}, 1, 1},
		{"match beside a malformed element", []string{"scores=5"}, map[string]any{"scores": []any{5, "x"}}, 1, 0},
		{"not equal beside a malformed element", []string{"scores!=5"}, map[string]any{"scores": []any{6, "x"}}, 1, 1},
		{"equal beside a malformed element", []string{"scores!=5"}, map[string]any{"scores": []any{5, "x"}}, 0, 1},
		{"malformed is not empty", []string{"scores!="}, map[string]any{"scores": []any{"x"}}, 1, 0},
		{"list for one value", []string{"count>1000"}, map[string]any{"count": []any{5000}}, 1, 0},
		{"absent", []string{"count>1000"}, nil, 0, 1},
		{"malformed but excluded by another clause", []string{"count>1000", "status=open"},
			map[string]any{"count": "5.000", "status": "closed"}, 0, 1},
	} {
		for bound, c := range map[string]metamodel.RelationConstraint{
			"max": {Where: tc.where, Max: new(0)}, "min": {Where: tc.where, Min: new(1)},
		} {
			t.Run(tc.name+"/"+bound, func(t *testing.T) {
				want := tc.want
				if bound == "min" {
					want = tc.wantMin
				}
				assertWhereViolations(t, c, tc.props, want)
			})
		}
	}
}

func assertWhereViolations(t *testing.T, c metamodel.RelationConstraint, props map[string]any, want int) {
	t.Helper()
	rule := metamodel.ValidationRule{Name: "r", Description: "bounded", EntityType: "ticket",
		Relations: map[string]metamodel.RelationConstraint{"has-review-response": c}}
	entities := []*entity.Entity{tkt("done"), {ID: "RR-1", Type: "review-response", Properties: props}}
	edges := [][3]string{{"TKT-1", "has-review-response", "RR-1"}}
	deps := relationWorkspace(t, rule, entities, edges)
	far := deps.Meta.Entities["review-response"].Properties
	far["scores"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger, List: true}
	far["count"] = metamodel.PropertyDef{Type: metamodel.PropertyTypeInteger}
	res := newWithGraph(t, deps, edges).Check(context.Background(), entities, nil)
	if res.HasErrors() || len(res.Violations) != want {
		t.Fatalf("violations = %+v, errors = %+v; want %d violations", res.Violations, res.LoadErrors, want)
	}
}

type recordingGraph struct {
	NullGraph
	selected []*entity.Entity
}

func (g *recordingGraph) ForCandidates(rows []*entity.Entity) Graph {
	g.selected = rows
	return g.NullGraph
}

func TestRelationBatchSelectsBeforeReading(t *testing.T) {
	one := 1
	rule := metamodel.ValidationRule{Name: "review", EntityType: "ticket", When: []string{"status=done"},
		Relations: map[string]metamodel.RelationConstraint{"has-review": {Min: &one}}}
	rows := []*entity.Entity{tkt("ready"), tkt("done")}
	rows[1].ID = "TKT-2"
	deps := relationWorkspace(t, rule, rows, nil)
	graph := &recordingGraph{}
	result := New(deps.Meta, deps).WithGraph(graph).CheckRule(t.Context(), rule, rows, nil)
	if len(graph.selected) != 1 || graph.selected[0] != rows[1] || len(result.Violations) != 1 || result.Violations[0].EntityID != "TKT-2" {
		t.Fatalf("selected %v, result %+v", graph.selected, result)
	}
}
