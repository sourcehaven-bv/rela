package transitions

import (
	"context"
	"errors"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// edgeListLookup answers OutgoingCounts and OutgoingCountsBatch from a fixed
// edge list through the shared [entity.Ref.OwnsEdge] rule.
type edgeListLookup struct {
	edges []*entity.Relation
	err   error
	batch int
}

func (l *edgeListLookup) OutgoingCounts(_ context.Context, from entity.Ref) (map[string]int, error) {
	if l.err != nil {
		return nil, l.err
	}
	counts := map[string]int{}
	for _, r := range l.edges {
		if from.OwnsEdge(r) {
			counts[r.Type]++
		}
	}
	return counts, nil
}

func (l *edgeListLookup) OutgoingCountsBatch(
	ctx context.Context, from []entity.Ref,
) (map[entity.Ref]map[string]int, error) {
	l.batch++
	out := map[entity.Ref]map[string]int{}
	for _, ref := range from {
		counts, err := l.OutgoingCounts(ctx, ref)
		if err != nil {
			return nil, err
		}
		out[ref] = counts
	}
	return out, nil
}

// facedCountsMeta is a faced type whose machine moves open -> done only
// when the row has a reviewed-by edge.
func facedCountsMeta() *metamodel.Metamodel {
	return &metamodel.Metamodel{
		Types: map[string]metamodel.CustomType{
			"work-status": {
				Values:  []string{"open", "done"},
				Initial: "open",
				Transitions: []metamodel.TransitionDef{
					{From: "open", To: "done", When: "has_relation(entity, 'reviewed-by')"},
				},
			},
		},
		Entities: map[string]metamodel.EntityDef{
			"doc": {
				Properties: map[string]metamodel.PropertyDef{"status": {Type: "work-status"}},
				Faces:      map[string]metamodel.FaceDef{"draft": {}, "published": {}},
			},
			"person": {},
		},
		Relations: map[string]metamodel.RelationDef{
			"reviewed-by": {From: []string{"doc"}, To: []string{"person"}, Scope: metamodel.ScopeContent},
		},
	}
}

func docAt(face, status string) *entity.Entity {
	e := ent("D-1", "doc", status)
	e.Face = entity.Face(face)
	return e
}

func doneAllowed(ctx context.Context, t *testing.T, set *Transitions, e *entity.Entity, lookup GraphLookup) bool {
	t.Helper()
	for _, v := range set.Performable(ctx, e, "status", inertGuard{}, lookup) {
		if v.To == "done" {
			return v.Allowed
		}
	}
	t.Fatalf("%s@%s: no verdict for done", e.ID, e.Face)
	return false
}

// has_relation counts the judged face's content edges and never another
// face's: only the draft has the edge, so only the draft may move.
func TestHasRelationCountsPerFace(t *testing.T) {
	set := mustCompile(t, facedCountsMeta())
	edges := []*entity.Relation{{From: "D-1", FromFace: "draft", Type: "reviewed-by", To: "P-1"}}
	for _, tc := range []struct {
		face string
		want bool
	}{
		{"draft", true},
		{"published", false},
	} {
		t.Run("live/"+tc.face, func(t *testing.T) {
			lookup := &edgeListLookup{edges: edges}
			if got := doneAllowed(context.Background(), t, set, docAt(tc.face, "open"), lookup); got != tc.want {
				t.Fatalf("allowed = %v, want %v", got, tc.want)
			}
		})
		t.Run("enforce/"+tc.face, func(t *testing.T) {
			lookup := &edgeListLookup{edges: edges}
			err := set.EnforceUpdate(context.Background(), docAt(tc.face, "open"), docAt(tc.face, "done"),
				inertGuard{}, lookup)
			if tc.want != (err == nil) || (!tc.want && !errors.Is(err, ErrPreconditionFailed)) {
				t.Fatalf("err = %v, want allowed=%v", err, tc.want)
			}
		})
	}
	t.Run("primed", func(t *testing.T) {
		lookup := &edgeListLookup{edges: edges}
		rows := []*entity.Entity{docAt("draft", "open"), docAt("published", "open")}
		ctx := set.PrimeTraversals(context.Background(), rows, lookup)
		if lookup.batch != 1 {
			t.Fatalf("batch queries = %d, want 1", lookup.batch)
		}
		lookup.edges = nil
		for _, e := range rows {
			if got, want := doneAllowed(ctx, t, set, e, lookup), e.Face == "draft"; got != want {
				t.Errorf("%s: allowed = %v, want %v", e.Face, got, want)
			}
		}
	})
}

// A lookup error refuses the move rather than reading as no edges.
func TestHasRelationLookupErrorRefuses(t *testing.T) {
	set := mustCompile(t, facedCountsMeta())
	lookup := &edgeListLookup{err: errors.New("store down")}
	if doneAllowed(context.Background(), t, set, docAt("draft", "open"), lookup) {
		t.Fatal("Performable allowed the move on a lookup error")
	}
	err := set.EnforceUpdate(context.Background(), docAt("draft", "open"), docAt("draft", "done"), inertGuard{}, lookup)
	if !errors.Is(err, ErrPreconditionFailed) {
		t.Fatalf("err = %v, want ErrPreconditionFailed", err)
	}
}

// Without a graph lookup a counting `when:` is refused, even when negated:
// no lookup is not the same as no edges.
func TestHasRelationNilLookupRefuses(t *testing.T) {
	meta := facedCountsMeta()
	ct := meta.Types["work-status"]
	ct.Transitions[0].When = "not has_relation(entity, 'reviewed-by')"
	meta.Types["work-status"] = ct
	set := mustCompile(t, meta)
	if doneAllowed(context.Background(), t, set, docAt("draft", "open"), nil) {
		t.Fatal("Performable allowed the move without a graph lookup")
	}
	err := set.EnforceUpdate(context.Background(), docAt("draft", "open"), docAt("draft", "done"), inertGuard{}, nil)
	if !errors.Is(err, ErrPreconditionFailed) {
		t.Fatalf("err = %v, want ErrPreconditionFailed", err)
	}
}

// A failed page count query is kept for every row of the page: each denies
// from the memo rather than querying live.
func TestPrimedCountsErrorIsKept(t *testing.T) {
	set := mustCompile(t, facedCountsMeta())
	lookup := &edgeListLookup{err: errors.New("store down")}
	rows := []*entity.Entity{docAt("draft", "open"), docAt("published", "open")}
	ctx := set.PrimeTraversals(context.Background(), rows, lookup)
	lookup.err = nil
	lookup.edges = []*entity.Relation{{From: "D-1", Type: "reviewed-by", To: "P-1"}}
	for _, e := range rows {
		if doneAllowed(ctx, t, set, e, lookup) {
			t.Errorf("%s: allowed after the page count query failed", e.Face)
		}
	}
	if lookup.batch != 1 {
		t.Fatalf("batch queries = %d, want 1", lookup.batch)
	}
}
