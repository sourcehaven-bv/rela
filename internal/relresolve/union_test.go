package relresolve_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/relresolve"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// typedRecorder answers per landing type: the gate records the hop's type,
// and the following match answers the ids listed for that type.
type typedRecorder struct {
	gated   []string
	deny    map[string]error
	answers map[string][]string
	current string
}

func (r *typedRecorder) gate(_ context.Context, _ string, hop acl.TraversalHop) (*store.RelationPredicate, error) {
	r.gated = append(r.gated, hop.EntityType)
	r.current = hop.EntityType
	if err := r.deny[hop.EntityType]; err != nil {
		return nil, err
	}
	return acl.UngatedTraversal(hop)
}

func (r *typedRecorder) match(_ context.Context, _ store.GraphQuery, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = slices.Contains(r.answers[r.current], id)
	}
	return out, nil
}

func unionMeta() *metamodel.Metamodel {
	m := meta()
	m.Relations["mentions"] = metamodel.RelationDef{From: []string{"ticket"}, To: []string{"ticket", "person"}}
	return m
}

func TestAnswer_UntypedUnionOrsOneGatedAnswerPerType(t *testing.T) {
	ids := []string{"T-1", "T-2", "T-3"}
	tests := []struct {
		name    string
		src     string
		deny    map[string]error
		want    []bool
		wantErr bool
	}{
		{name: "any type matches", src: "related(entity, 'mentions')", want: []bool{true, true, false}},
		{
			name: "a denied type matches nothing", src: "related(entity, 'mentions')",
			deny: map[string]error{"person": acl.ErrTraversalDenied}, want: []bool{true, false, false},
		},
		{
			name: "another gate error fails the answer", src: "related(entity, 'mentions')",
			deny: map[string]error{"person": errors.New("boom")}, wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := &typedRecorder{deny: tc.deny, answers: map[string][]string{
				"ticket": {"T-1"}, "person": {"T-2"},
			}}
			b, err := relresolve.NewBinder(unionMeta(), r.gate, r.match)
			if err != nil {
				t.Fatal(err)
			}
			prog := compile(t, tc.src)
			bound, err := b.Bind(context.Background(), "ticket", ids, prog)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want an error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(r.gated, []string{"ticket", "person"}) {
				t.Fatalf("gated types = %v, want ticket then person", r.gated)
			}
			for i, id := range ids {
				got, err := bound(id)(row(id), prog.Traversals()[0])
				if err != nil {
					t.Fatal(err)
				}
				if got != tc.want[i] {
					t.Errorf("%s: got %v, want %v", id, got, tc.want[i])
				}
			}
		})
	}
}

func TestAnswer_UntypedUnionReusesAnExplicitTypedAnswer(t *testing.T) {
	r := &typedRecorder{answers: map[string][]string{"ticket": {"T-1"}}}
	b, err := relresolve.NewBinder(unionMeta(), r.gate, r.match)
	if err != nil {
		t.Fatal(err)
	}
	prog := compile(t, "related(entity, 'mentions', { type = 'ticket' }) or related(entity, 'mentions')")
	if _, err := b.Bind(context.Background(), "ticket", []string{"T-1"}, prog); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.gated, []string{"ticket", "person"}) {
		t.Fatalf("gated types = %v, want each type once", r.gated)
	}
}

func TestStoreBinder_UntypedUnionMatchesEveryTargetType(t *testing.T) {
	ctx := context.Background()
	st := memstore.New()
	for _, e := range []*entity.Entity{
		{ID: "T-1", Type: "ticket"}, {ID: "T-2", Type: "ticket"}, {ID: "T-3", Type: "ticket"},
		{ID: "T-9", Type: "ticket"}, {ID: "P-1", Type: "person"},
	} {
		if err := st.CreateEntity(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for src, dst := range map[string]string{"T-1": "T-9", "T-2": "P-1"} {
		if _, err := st.CreateRelation(ctx, entity.RelationKey{From: src, Type: "mentions", To: dst}, nil); err != nil {
			t.Fatal(err)
		}
	}
	b, err := relresolve.NewStoreBinder(unionMeta(), relresolve.Ungated, st)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"T-1", "T-2", "T-3"}
	for src, want := range map[string]map[string]bool{
		"related(entity, 'mentions')":                      {"T-1": true, "T-2": true},
		"related(entity, 'mentions', { type = 'person' })": {"T-2": true},
		"related(entity, 'mentions', { id = 'P-1' })":      {"T-2": true},
	} {
		t.Run(src, func(t *testing.T) {
			prog := compile(t, src)
			bound, err := b.Bind(ctx, "ticket", ids, prog)
			if err != nil {
				t.Fatal(err)
			}
			for _, id := range ids {
				got, err := bound(id)(row(id), prog.Traversals()[0])
				if err != nil || got != want[id] {
					t.Errorf("%s: got (%v, %v), want %v", id, got, err, want[id])
				}
			}
		})
	}
}

func TestAnswer_TypedSpecAfterUntypedReusesItsPart(t *testing.T) {
	r := &typedRecorder{answers: map[string][]string{"ticket": {"T-1"}}}
	b, err := relresolve.NewBinder(unionMeta(), r.gate, r.match)
	if err != nil {
		t.Fatal(err)
	}
	prog := compile(t, "related(entity, 'mentions') or related(entity, 'mentions', { type = 'ticket' })")
	bound, err := b.Bind(context.Background(), "ticket", []string{"T-1"}, prog)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.gated, []string{"ticket", "person"}) {
		t.Fatalf("gated types = %v, want each type once", r.gated)
	}
	for _, spec := range prog.Traversals() {
		if got, err := bound("T-1")(row("T-1"), spec); err != nil || !got {
			t.Errorf("%v: got (%v, %v), want true", spec.EntityType, got, err)
		}
	}
}

func TestAnswer_UntypedUnionPartErrorNamesTheType(t *testing.T) {
	r := &typedRecorder{deny: map[string]error{"person": acl.ErrTraversalUnsupported}}
	b, err := relresolve.NewBinder(unionMeta(), r.gate, r.match)
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.Bind(context.Background(), "ticket", []string{"T-1"}, compile(t, "related(entity, 'mentions')"))
	if !errors.Is(err, acl.ErrTraversalUnsupported) {
		t.Fatalf("err = %v, want ErrTraversalUnsupported", err)
	}
	for _, part := range []string{`"mentions"`, `"person"`, "type="} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not name %s", err, part)
		}
	}
}
