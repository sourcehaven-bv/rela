package entitymanager_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/templating"
)

const edgeGateMetamodel = `version: "1.0"
entities:
  task:
    label: Task
    plural: tasks
    id_type: manual
    properties:
      title: {type: string}
      lines:
        type: rows
        rows:
          max: 5
          fields:
            item: {type: string}
          refs:
            item: uses
  part:
    label: Part
    id_type: manual
    properties:
      title: {type: string}
relations:
  blocks: {label: blocks, from: [task], to: [task]}
  relates: {label: relates, from: [task], to: [task]}
  uses: {label: uses, from: [task], to: [part]}
`

var (
	storedEdge = entity.RelationKey{From: "T-1", Type: "blocks", To: "T-2"}
	freshEdge  = entity.RelationKey{From: "T-1", Type: "blocks", To: "T-3"}
)

// edgeGateFixture seeds T-1 blocks T-2, the tasks T-3 and T-4, and the parts
// P-1 and P-2, and returns an ungated manager whose gate is gate.
func edgeGateFixture(
	t *testing.T, gate entitymanager.FieldWriteGate,
) (*entitymanager.Manager, store.Store, *audit.Memory) {
	t.Helper()
	ctx := context.Background()
	meta, err := metamodel.Parse([]byte(edgeGateMetamodel))
	require.NoError(t, err)
	st := memstore.New()
	for _, id := range []string{"T-1", "T-2", "T-3", "T-4"} {
		require.NoError(t, st.CreateEntity(ctx, entity.New(id, "task")))
	}
	for _, id := range []string{"P-1", "P-2"} {
		require.NoError(t, st.CreateEntity(ctx, entity.New(id, "part")))
	}
	_, err = st.CreateRelation(ctx, storedEdge, nil)
	require.NoError(t, err)
	sink := audit.NewMemory()
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: partsTemplater{}, Audit: sink, ACL: acl.NopACL{},
		Transitions: transitions.NoTransitions(), FieldGate: gate,
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	require.NoError(t, err)
	return mgr, st, sink
}

// partsTemplater gives a task created from the "kit" variant a reference to
// P-2.
type partsTemplater struct{ nopTemplater }

func (partsTemplater) EntityTemplate(_ context.Context, typ, variant string) (*templating.Template, error) {
	if typ != "task" || variant != "kit" {
		return nil, nil //nolint:nilnil // miss is not an error at this layer
	}
	return &templating.Template{Properties: newTask("", "P-2").Properties}, nil
}

// storedShape lists every entity and edge of st, to compare before and after.
func storedShape(t *testing.T, st store.Store) []string {
	t.Helper()
	var out []string
	for e, err := range st.ListEntities(context.Background(), store.EntityQuery{Faces: store.AllFaces()}) {
		require.NoError(t, err)
		out = append(out, e.ID)
	}
	for r, err := range st.ListRelations(context.Background(), store.RelationQuery{}) {
		require.NoError(t, err)
		out = append(out, r.From+" "+r.Type+" "+r.To)
	}
	slices.Sort(out)
	return out
}

func newTask(id string, parts ...string) *entity.Entity {
	e := entity.New(id, "task")
	if len(parts) > 0 {
		rows := make([]any, len(parts))
		for i, p := range parts {
			rows[i] = map[string]any{"item": p}
		}
		e.Properties = map[string]any{"lines": rows}
	}
	return e
}

// edgeWrite is one manager call that adds or removes an edge.
type edgeWrite struct {
	name string
	// denied is the gate operation that refuses it, as in
	// recordingGate.edgesDenied.
	denied string
	run    func(ctx context.Context, m *entitymanager.Manager) error
}

func edgeWrites() []edgeWrite {
	linked := func(lc entitymanager.LinkedCreate) func(context.Context, *entitymanager.Manager) error {
		return func(ctx context.Context, m *entitymanager.Manager) error {
			own := lc
			own.Entity, own.Options.ID = newTask("T-9"), "T-9"
			_, err := entitymanager.CreateLinked(ctx, m, own)
			return err
		}
	}
	replace := func(creates []entitymanager.RelationCreate, removes []entity.RelationKey,
	) func(context.Context, *entitymanager.Manager) error {
		return func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.ReplaceRelations(ctx, creates, removes)
			return err
		}
	}
	batch := func(rels ...entitymanager.BatchRelation) func(context.Context, *entitymanager.Manager) error {
		return func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := entitymanager.CreateBatch(ctx, m, entitymanager.Batch{
				Entities: []entitymanager.BatchEntity{
					{Entity: newTask("T-9"), Options: entity.CreateOptions{ID: "T-9"}},
				},
				Relations: rels,
			})
			return err
		}
	}
	return []edgeWrite{
		{"create", "create:blocks", func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.CreateRelation(ctx, freshEdge, entity.RelationOptions{})
			return err
		}},
		{"delete", "remove:blocks", func(ctx context.Context, m *entitymanager.Manager) error {
			return m.DeleteRelation(ctx, storedEdge)
		}},
		{"replace adds", "create:blocks", replace([]entitymanager.RelationCreate{
			{Key: entity.RelationKey{From: "T-1", Type: "relates", To: "T-3"}}, {Key: freshEdge},
		}, nil)},
		{"replace removes", "remove:blocks", replace([]entitymanager.RelationCreate{
			{Key: entity.RelationKey{From: "T-1", Type: "relates", To: "T-3"}},
		}, []entity.RelationKey{storedEdge})},
		{"linked create, outgoing", "create:blocks", linked(entitymanager.LinkedCreate{
			RelateType: "blocks", RelateTo: "T-1"})},
		{"linked create, incoming", "create:blocks", linked(entitymanager.LinkedCreate{
			RelateType: "blocks", RelateFrom: "T-1"})},
		{"batch from a new entity", "create:blocks", batch(
			entitymanager.BatchRelation{From: local(0), Type: "relates", To: existing("T-1")},
			entitymanager.BatchRelation{From: local(0), Type: "blocks", To: existing("T-1")})},
		{"batch from a stored entity", "create:blocks", batch(
			entitymanager.BatchRelation{From: existing("T-1"), Type: "blocks", To: local(0)})},
		{"row reference on create", "create:uses", func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.CreateEntity(ctx, newTask("T-9", "P-1"), entity.CreateOptions{ID: "T-9"})
			return err
		}},
		{"row reference on update", "create:uses", func(ctx context.Context, m *entitymanager.Manager) error {
			_, err := m.PatchEntity(ctx, "T-3", entity.Patch{Properties: newTask("", "P-1").Properties})
			return err
		}},
	}
}

// TestRelationRules_EveryManagerWrite pins TKT-ZNS7V8: each write that adds
// or removes an edge asks the relation rules on a field-gated handle, writes
// nothing when they refuse, and leaves one denied-write record. The default
// handle is not asked.
func TestRelationRules_EveryManagerWrite(t *testing.T) {
	t.Parallel()
	for _, w := range edgeWrites() {
		t.Run(w.name, func(t *testing.T) {
			t.Parallel()
			gate := &recordingGate{edgesDenied: map[string]bool{w.denied: true}}
			mgr, st, sink := edgeGateFixture(t, gate)
			before := storedShape(t, st)

			require.ErrorContains(t, w.run(writer(), entitymanager.FieldGated(mgr)), "relation denied: "+w.denied)
			require.Equal(t, before, storedShape(t, st))
			require.Equal(t, 1, countOps(sink.Records(), audit.OpDeniedWrite))

			gate.edgeCalls = nil
			require.NoError(t, w.run(writer(), mgr), "the default handle")
			require.Empty(t, gate.edgeCalls)
			require.NotEqual(t, before, storedShape(t, st))
		})
		t.Run(w.name+" allowed", func(t *testing.T) {
			t.Parallel()
			gate := &recordingGate{}
			mgr, st, _ := edgeGateFixture(t, gate)
			before := storedShape(t, st)
			require.NoError(t, w.run(writer(), entitymanager.FieldGated(mgr)))
			require.NotEmpty(t, gate.edgeCalls)
			require.NotEqual(t, before, storedShape(t, st))
		})
	}
}

// TestRelationRules_RowRefRemoval pins that dropping a row reference asks the
// remove rule, judged on the stored row.
func TestRelationRules_RowRefRemoval(t *testing.T) {
	t.Parallel()
	gate := &recordingGate{edgesDenied: map[string]bool{"remove:uses": true}}
	mgr, st, _ := edgeGateFixture(t, gate)
	_, err := mgr.CreateEntity(writer(), newTask("T-9", "P-1", "P-2"), entity.CreateOptions{ID: "T-9"})
	require.NoError(t, err)
	before := storedShape(t, st)

	_, err = entitymanager.FieldGated(mgr).PatchEntity(writer(), "T-9",
		entity.Patch{Properties: newTask("", "P-1").Properties})
	require.ErrorContains(t, err, "relation denied: remove:uses")
	require.Equal(t, before, storedShape(t, st))
}

// TestRelationRules_StoredStateAnswersFirst pins that an edge that is already
// there, or already gone, gives the same answer as without the rules.
func TestRelationRules_StoredStateAnswersFirst(t *testing.T) {
	t.Parallel()
	gate := &recordingGate{edgesDenied: map[string]bool{"create:blocks": true, "remove:blocks": true}}
	mgr, st, sink := edgeGateFixture(t, gate)
	gated := entitymanager.FieldGated(mgr)
	before := storedShape(t, st)

	_, err := gated.CreateRelation(writer(), storedEdge, entity.RelationOptions{})
	require.ErrorIs(t, err, entitymanager.ErrRelationAlreadyExists)
	require.ErrorIs(t, gated.DeleteRelation(writer(), freshEdge), store.ErrNotFound)
	_, err = gated.ReplaceRelations(writer(), []entitymanager.RelationCreate{{Key: storedEdge}}, nil)
	require.ErrorIs(t, err, entitymanager.ErrRelationAlreadyExists)
	_, err = gated.ReplaceRelations(writer(), nil, []entity.RelationKey{freshEdge})
	require.NoError(t, err, "removing an absent edge is a no-op")

	require.Empty(t, gate.edgeCalls)
	require.Equal(t, before, storedShape(t, st))
	require.Zero(t, countOps(sink.Records(), audit.OpDeniedWrite))
}

// TestRelationRules_CascadeDeleteUnaffected pins the decision that deleting an
// entity with its edges asks the entity delete grant and not the remove rule.
func TestRelationRules_CascadeDeleteUnaffected(t *testing.T) {
	t.Parallel()
	gate := &recordingGate{edgesDenied: map[string]bool{"remove:blocks": true}}
	mgr, st, _ := edgeGateFixture(t, gate)
	_, err := entitymanager.FieldGated(mgr).DeleteEntity(writer(), "T-1", true)
	require.NoError(t, err)
	_, err = st.GetRelation(context.Background(), storedEdge)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.Empty(t, gate.edgeCalls)
}

// TestRelationRules_TemplateReferenceUnaffected pins a decided exception: a
// reference a template supplies is the operator's, on a field-gated handle too.
func TestRelationRules_TemplateReferenceUnaffected(t *testing.T) {
	t.Parallel()
	gate := &recordingGate{edgesDenied: map[string]bool{"create:uses": true}}
	mgr, st, _ := edgeGateFixture(t, gate)
	gated := entitymanager.FieldGated(mgr)

	_, err := gated.CreateEntity(writer(), newTask("T-9"), entity.CreateOptions{ID: "T-9", Variant: "kit"})
	require.NoError(t, err)
	_, err = st.GetRelation(context.Background(), entity.RelationKey{From: "T-9", Type: "uses", To: "P-2"})
	require.NoError(t, err)
	require.Empty(t, gate.edgeCalls)
}

// TestRelationRules_ScopeClearUnaffected pins a decided exception: the edge a
// `within:` scope clears after the caller's change is not judged.
func TestRelationRules_ScopeClearUnaffected(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(scopedMetamodel))
	require.NoError(t, err)
	gate := &recordingGate{edgesDenied: map[string]bool{"remove:under_heading": true}}
	f := &scopedFixture{st: memstore.New(), log: audit.NewMemory()}
	f.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: f.st, Meta: meta, Templater: nopTemplater{}, Audit: f.log, ACL: acl.NopACL{},
		Transitions: transitions.NoTransitions(), FieldGate: gate, AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	require.NoError(t, err)
	ctx := t.Context()
	w := f.world(ctx, t)
	require.NoError(t, f.link(ctx, w.todo, "under_heading", w.h1))

	_, err = entitymanager.FieldGated(f.mgr).ReplaceRelations(ctx,
		[]entitymanager.RelationCreate{{Key: skey(w.todo, "in_project", w.p2)}},
		[]entity.RelationKey{skey(w.todo, "in_project", w.p1)})
	require.NoError(t, err)
	require.Empty(t, f.targets(ctx, t, w.todo, "under_heading"))
	require.Len(t, gate.edgeCalls, 2, "only the caller's own two edges: %v", gate.edgeCalls)
}

// failingSourceStore fails every read of a stored edge once armed.
type failingSourceStore struct {
	store.Store
	armed bool
}

var errSourceRead = errors.New("disk gone")

func (s *failingSourceStore) GetRelation(ctx context.Context, key entity.RelationKey) (*entity.Relation, error) {
	if s.armed {
		return nil, errSourceRead
	}
	return s.Store.GetRelation(ctx, key)
}

// TestRelationRules_ReadFailureRefuses pins that a failed read is the error of
// the write and never an allowed one.
func TestRelationRules_ReadFailureRefuses(t *testing.T) {
	t.Parallel()
	meta, err := metamodel.Parse([]byte(edgeGateMetamodel))
	require.NoError(t, err)
	inner := memstore.New()
	for _, id := range []string{"T-1", "T-2"} {
		require.NoError(t, inner.CreateEntity(context.Background(), entity.New(id, "task")))
	}
	_, err = inner.CreateRelation(context.Background(), storedEdge, nil)
	require.NoError(t, err)
	st := &failingSourceStore{Store: inner, armed: true}
	mgr, err := entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: nopTemplater{}, Audit: audit.Nop{}, ACL: acl.NopACL{},
		Transitions: transitions.NoTransitions(), FieldGate: &recordingGate{},
		AnchorGuard: entitymanager.NopAnchorGuard{},
	})
	require.NoError(t, err)
	require.ErrorIs(t, entitymanager.FieldGated(mgr).DeleteRelation(writer(), storedEdge), errSourceRead)
	_, err = inner.GetRelation(context.Background(), storedEdge)
	require.NoError(t, err)
}
