package lua

import (
	"context"
	"errors"
	"io"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// proposingFake records writes and stores nothing. It is the writer and the
// [ProposedRows] of one script.
type proposingFake struct {
	Mutator

	created map[string]*entity.Entity
	patches map[string]map[string]any
	calls   []string
}

func (f *proposingFake) CreateEntity(
	_ context.Context, e *entity.Entity, opts entity.CreateOptions,
) (*entity.CreateResult, error) {
	out := e.Clone()
	out.ID, out.Face = "T-9", opts.Face
	f.created[out.ID] = out
	f.calls = append(f.calls, "create "+out.ID)
	return &entity.CreateResult{Entity: out}, nil
}

func (f *proposingFake) PatchEntity(_ context.Context, id string, p entity.Patch) (*entity.UpdateResult, error) {
	f.calls = append(f.calls, "patch "+id)
	if e := f.created[id]; e != nil {
		maps.Copy(e.Properties, p.Properties)
		return &entity.UpdateResult{Entity: e}, nil
	}
	f.patches[id] = p.Properties
	return &entity.UpdateResult{Entity: &entity.Entity{ID: id, Type: "ticket"}}, nil
}

func (f *proposingFake) DeleteEntity(_ context.Context, id string, _ bool) (*entity.DeleteResult, error) {
	f.calls = append(f.calls, "delete "+id)
	return &entity.DeleteResult{}, nil
}

func (f *proposingFake) CreateRelation(
	_ context.Context, key entity.RelationKey, _ entity.RelationOptions,
) (*entity.Relation, error) {
	f.calls = append(f.calls, "relate "+key.From+" "+key.To)
	return &entity.Relation{From: key.From, Type: key.Type, To: key.To}, nil
}

func (f *proposingFake) DeleteRelation(_ context.Context, key entity.RelationKey) error {
	f.calls = append(f.calls, "unrelate "+key.From+" "+key.To)
	return nil
}

func (f *proposingFake) Created(id string) []*entity.Entity {
	if e := f.created[id]; e != nil {
		return []*entity.Entity{e.Clone()}
	}
	return nil
}

func (*proposingFake) CreatedFaces(string) []*entity.Entity { return nil }

func (f *proposingFake) Overlay(row *entity.Entity) *entity.Entity {
	out := row.Clone()
	maps.Copy(out.Properties, f.patches[row.ID])
	return out
}

// runWithProposals runs src over a graph with T-1, whose writes go to the
// returned fake. The script proposes when rows is true.
func runWithProposals(t *testing.T, rows bool, src string) (*proposingFake, error) {
	t.Helper()
	st := memstore.New()
	require.NoError(t, st.CreateEntity(context.Background(), &entity.Entity{
		ID: "T-1", Type: "ticket", Properties: map[string]any{"title": "stored", "status": "open"},
	}))
	f := &proposingFake{created: map[string]*entity.Entity{}, patches: map[string]map[string]any{}}
	deps := newMockWorkspace(t).services(t.TempDir())
	deps.VisibleReader = visibility.Unrestricted(st).WithWorld(visibility.WorldOf(store.TrivialScope()))
	deps.EntityManager = f
	deps.ElevatedManager = refusingWrites{}
	if rows {
		deps.Proposed = f
	}
	r := NewWriter(deps, io.Discard, WithContext(writemode.With(context.Background(), writemode.Propose)))
	defer r.Close()
	return f, r.RunString(src)
}

func TestProposed_LaterWritesFindWhatTheScriptCreates(t *testing.T) {
	f, err := runWithProposals(t, true, `
local e = rela.create_entity("ticket", {title = "New"})
assert(e.id == "T-9" and e.properties.title == "New", "create returns the row")
local u = rela.update_entity(e.id, {status = "done"})
assert(u.properties.title == "New" and u.properties.status == "done", "update returns the changed row")
rela.create_relation(e.id, "depends-on", "T-1")
rela.delete_relation("T-1", "depends-on", e.id)
rela.delete_entity(e.id)
assert(rela.get_entity(e.id) == nil, "a read shows the graph")`)
	require.NoError(t, err)
	assert.Equal(t, []string{"create T-9", "patch T-9", "relate T-9 T-1", "unrelate T-1 T-9", "delete T-9"}, f.calls)
}

func TestProposed_UpdateReturnsTheStoredRowWithTheChange(t *testing.T) {
	_, err := runWithProposals(t, true, `
local u = rela.update_entity("T-1", {status = "done"})
assert(u.properties.title == "stored" and u.properties.status == "done", "stored row with the change on top")
assert(rela.get_entity("T-1").properties.status == "open", "a read shows the graph")`)
	require.NoError(t, err)
}

func TestProposed_MissingEntityStaysMissing(t *testing.T) {
	for _, src := range []string{
		`rela.update_entity("T-9", {status = "done"})`,
		`rela.delete_entity("T-9")`,
		`rela.create_relation("T-1", "depends-on", "T-9")`,
		`rela.delete_relation("T-9", "depends-on", "T-1")`,
	} {
		f, err := runWithProposals(t, true, src)
		require.ErrorContains(t, err, "entity not found: T-9", src)
		assert.Empty(t, f.calls)
	}
	_, err := runWithProposals(t, false, `
local e = rela.create_entity("ticket", {title = "New"})
rela.create_relation(e.id, "depends-on", "T-1")`)
	require.ErrorContains(t, err, "entity not found: T-9", "only a proposing script finds what is not stored")
}

var errElevatedRefused = errors.New("the entity manager refuses")

// refusingWrites is the entity manager as an elevated write of a proposing
// script reaches it.
type refusingWrites struct{ Mutator }

func (refusingWrites) CreateRelation(
	context.Context, entity.RelationKey, entity.RelationOptions,
) (*entity.Relation, error) {
	return nil, errElevatedRefused
}

// TestProposed_ElevatedWritesAreNotProposed pins that a write through the
// bypass_acl handle never reaches the proposals.
func TestProposed_ElevatedWritesAreNotProposed(t *testing.T) {
	f, err := runWithProposals(t, true, `
rela.bypass_acl(function(admin) admin.create_relation("T-1", "depends-on", "T-1") end)`)
	require.ErrorContains(t, err, errElevatedRefused.Error())
	assert.Empty(t, f.calls)
}
