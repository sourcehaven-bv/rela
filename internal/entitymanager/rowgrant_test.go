package entitymanager_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storetest"
)

const rowGrantMetaYAML = `version: "1.0"
entities:
  initiative:
    label: Initiative
    plural: initiatives
    id_prefix: "I-"
    id_type: manual
    properties:
      title: {type: string}
      privacy: {type: string}
      status: {type: string}
relations:
  blocks:
    label: blocks
    from: [initiative]
    to: [initiative]
`

const rowGrantPolicy = `
roles:
  member:
    read:
      - {type: initiative, when: "entity.privacy == 'team'"}
    create: [initiative]
    update:
      - {type: initiative, when: "entity.status == 'draft'"}
    delete: [initiative]
    rename: [initiative]
assignments: {mia: member}
`

// rowGrantFixture is a manager under [rowGrantPolicy]. beforeTx, when set,
// runs once before the next store transaction: another writer who lands
// between the manager's first check and its write.
type rowGrantFixture struct {
	st       store.Store
	mgr      *entitymanager.Manager
	aud      *audit.Memory
	ctx      context.Context //nolint:containedctx // table fixture
	beforeTx func()
	counting *storetest.Counting
}

type interferingStore struct {
	store.Store
	fx *rowGrantFixture
}

func (s interferingStore) Tx(ctx context.Context, fn func(store.Store) error) error {
	if run := s.fx.beforeTx; run != nil {
		s.fx.beforeTx = nil
		run()
	}
	return s.Store.Tx(ctx, fn)
}

func (s interferingStore) SoftDelete() store.SoftDeleter {
	return s.fx.st.(store.SoftDeleteProvider).SoftDelete()
}

func newRowGrantFixture(t *testing.T, b concBackend) *rowGrantFixture {
	t.Helper()
	st := b.open(t)
	meta, err := metamodel.Parse([]byte(rowGrantMetaYAML))
	require.NoError(t, err)
	policy, err := acl.LoadPolicyBytes([]byte(rowGrantPolicy))
	require.NoError(t, err)
	acltest.CompileRowConditions(t, policy)
	counting := storetest.NewCounting(st)
	d, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(st), counting)
	require.NoError(t, err)
	fx := &rowGrantFixture{st: st, aud: audit.NewMemory(), counting: counting}
	fx.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: interferingStore{Store: counting, fx: fx}, Meta: meta, Templater: nopTemplater{}, Audit: fx.aud,
		ACL: d, Transitions: transitions.NoTransitions(),
		FieldGate:      entitymanager.AllowAllFieldGate{},
		CopyReadGate:   entitymanager.AllowAllCopyReadGate{},
		CopyVisibility: allowAllCopyVisibility(t, st),
		AnchorGuard:    entitymanager.NopAnchorGuard{},
		ReservedIDs:    reservedIDs{},
	})
	require.NoError(t, err)
	fx.ctx = acltest.Bind(principal.With(t.Context(),
		principal.Principal{User: "mia", Tool: principal.ToolDataEntry}), t, d)
	for id, props := range map[string][2]string{
		"I-open": {"team", "draft"}, "I-closed": {"team", "final"}, "I-private": {"private", "draft"},
	} {
		require.NoError(t, st.CreateEntity(t.Context(), initiative(id, props[0], props[1])))
	}
	return fx
}

func initiative(id, privacy, status string) *entity.Entity {
	return &entity.Entity{ID: id, Type: "initiative", Properties: map[string]any{
		"title": "Title " + id, "privacy": privacy, "status": status,
	}}
}

func (f *rowGrantFixture) row(t *testing.T, id string) *entity.Entity {
	t.Helper()
	e, err := f.st.GetEntity(t.Context(), entity.Ref{ID: id})
	require.NoError(t, err)
	return e
}

func retitle() entity.Patch {
	return entity.Patch{Properties: map[string]any{"title": "New"}}
}

func TestRowGrants_Writes(t *testing.T) {
	t.Parallel()
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			t.Parallel()
			f := newRowGrantFixture(t, b)

			_, err := f.mgr.PatchEntity(f.ctx, "I-open", retitle())
			require.NoError(t, err)
			_, err = f.mgr.PatchEntity(f.ctx, "I-closed", retitle())
			requireForbidden(t, err)
			_, err = f.mgr.PatchEntity(f.ctx, "I-private", retitle())
			require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)

			_, err = f.mgr.PatchEntity(f.ctx, "I-open", entity.Patch{Properties: map[string]any{"status": "final"}})
			require.NoError(t, err, "the condition is judged on the stored row, not on the new values")

			_, err = f.mgr.RenameEntity(f.ctx, "I-private", "I-mine", entity.RenameOptions{})
			require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)
			_, err = f.mgr.RenameEntity(f.ctx, "I-closed", "I-done", entity.RenameOptions{})
			require.NoError(t, err)

			_, err = f.mgr.DeleteEntity(f.ctx, "I-private", false)
			require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)
			_, err = f.mgr.DeleteEntity(f.ctx, "I-done", false)
			require.NoError(t, err, "a plain delete covers every row the role reads")
		})
	}
}

// TestRowGrants_RecheckedInTx pins that a write is judged on the row it
// changes: another writer who makes the condition fail after the first check
// causes a refusal, with one denied-write record.
func TestRowGrants_RecheckedInTx(t *testing.T) {
	t.Parallel()
	writes := map[string]func(f *rowGrantFixture) error{
		"update": func(f *rowGrantFixture) error {
			e := initiative("I-open", "team", "draft")
			e.Properties["title"] = "Taken over"
			_, err := f.mgr.UpdateEntity(f.ctx, e)
			return err
		},
		"delete": func(f *rowGrantFixture) error {
			_, err := f.mgr.DeleteEntity(f.ctx, "I-open", false)
			return err
		},
		"soft delete": func(f *rowGrantFixture) error {
			_, err := entitymanager.SoftDeleteEntity(f.ctx, f.mgr, "I-open")
			return err
		},
		"rename": func(f *rowGrantFixture) error {
			_, err := f.mgr.RenameEntity(f.ctx, "I-open", "I-mine", entity.RenameOptions{})
			return err
		},
	}
	for _, b := range concBackends {
		for name, write := range writes {
			t.Run(b.name+"/"+name, func(t *testing.T) {
				t.Parallel()
				f := newRowGrantFixture(t, b)
				f.beforeTx = func() {
					if err := f.st.UpdateEntity(context.Background(), initiative("I-open", "private", "draft")); err != nil {
						t.Errorf("interfering update: %v", err)
					}
				}
				requireForbidden(t, write(f))
				require.Equal(t, "Title I-open", f.row(t, "I-open").GetString("title"))
				denied := slices.DeleteFunc(f.aud.Records(), func(r audit.Record) bool { return r.Op != audit.OpDeniedWrite })
				require.Len(t, denied, 1)
			})
		}
	}
}

// TestRowGrants_RestoreFollowsTheDeleteCondition pins that a conditional
// `delete:` also decides the undo, judged on the deleted row.
func TestRowGrants_RestoreFollowsTheDeleteCondition(t *testing.T) {
	t.Parallel()
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			t.Parallel()
			f := newRowGrantFixture(t, b)
			_, err := entitymanager.SoftDeleteEntity(f.ctx, f.mgr, "I-open")
			require.NoError(t, err)
			_, err = entitymanager.RestoreEntity(f.ctx, f.mgr, "I-open")
			require.NoError(t, err)
			require.Equal(t, "Title I-open", f.row(t, "I-open").GetString("title"))

			_, err = f.st.(store.SoftDeleteProvider).SoftDelete().MarkDeleted(t.Context(), "I-private", "someone")
			require.NoError(t, err)
			_, err = entitymanager.RestoreEntity(f.ctx, f.mgr, "I-private")
			requireForbidden(t, err)
		})
	}
}

// TestRowGrants_UpdateGrantIsRechecked pins that a grant made before the row
// changed does not carry the old verdict into the write.
func TestRowGrants_UpdateGrantIsRechecked(t *testing.T) {
	t.Parallel()
	f := newRowGrantFixture(t, concBackends[0])
	grant, err := f.mgr.AuthorizeUpdate(f.ctx, f.row(t, "I-open"))
	require.NoError(t, err)
	require.NoError(t, f.st.UpdateEntity(t.Context(), initiative("I-open", "team", "final")))
	_, err = grant.PatchEntity(f.ctx, "I-open", retitle())
	requireForbidden(t, err)
}

// TestRowGrants_LinkFromANewEntity pins that an edge from an entity without
// an id yet follows the `create:` grant, which takes no condition.
func TestRowGrants_LinkFromANewEntity(t *testing.T) {
	t.Parallel()
	f := newRowGrantFixture(t, concBackends[0])
	require.NoError(t, entitymanager.CheckRelate(f.ctx, f.mgr, "blocks", "initiative", ""))
	res, err := entitymanager.CreateLinked(f.ctx, f.mgr, entitymanager.LinkedCreate{
		Entity: initiative("I-linked", "private", "final"), RelateType: "blocks", RelateTo: "I-open",
		Options: entity.CreateOptions{ID: "I-linked"},
	})
	require.NoError(t, err)
	require.NoError(t, res.FollowUpErr)
}

// TestRowGrants_PlanAsksTheLiveQuestion pins that a proposal follows the same
// conditions as a live write, also for a link from an entity that the same
// proposal creates.
func TestRowGrants_PlanAsksTheLiveQuestion(t *testing.T) {
	t.Parallel()
	f := newRowGrantFixture(t, concBackends[0])
	planner, err := entitymanager.NewChangesets(f.mgr, &askedEdgeGate{denied: map[string]bool{}})
	require.NoError(t, err)
	_, err = planner.Plan(f.ctx, nil, patchOp("I-open", map[string]any{"title": "New"}))
	require.NoError(t, err)
	_, err = planner.Plan(f.ctx, nil, patchOp("I-closed", map[string]any{"title": "New"}))
	requireForbidden(t, err)
	_, err = planner.Plan(f.ctx, nil, patchOp("I-private", map[string]any{"title": "New"}))
	require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)
	_, err = planner.Plan(f.ctx, nil, relateOp("I-closed", "blocks", "I-open"))
	requireForbidden(t, err)

	created, err := planner.Plan(f.ctx, nil, entitymanager.ChangeOp{
		Kind: entitymanager.ChangeCreate, Type: "initiative", Ref: row("I-planned"),
		Values: map[string]any{"title": "Planned", "privacy": "private"},
	})
	require.NoError(t, err)
	created.Op.Seq = 1
	_, err = planner.Plan(f.ctx, []entitymanager.ChangeOp{created.Op}, relateOp("I-planned", "blocks", "I-open"))
	require.NoError(t, err)
}

// TestRowGrants_CascadeCost pins that a cascade asks the conditions of all
// its sources in one batch, and records one refusal per kind of edge.
func TestRowGrants_CascadeCost(t *testing.T) {
	t.Parallel()
	reads := map[int]int{}
	for _, n := range []int{5, 40} {
		f := newRowGrantFixture(t, concBackends[0])
		require.NoError(t, f.st.CreateEntity(t.Context(), initiative("I-hub", "team", "draft")))
		for i := range n {
			id := fmt.Sprintf("I-src%d", i)
			require.NoError(t, f.st.CreateEntity(t.Context(), initiative(id, "private", "draft")))
			_, err := f.st.CreateRelation(t.Context(), entity.RelationKey{From: id, Type: "blocks", To: "I-hub"}, nil)
			require.NoError(t, err)
		}
		f.counting.Reset()
		_, err := f.mgr.DeleteEntity(f.ctx, "I-hub", true)
		requireForbidden(t, err)
		calls := f.counting.Calls()
		reads[n] = calls["MatchingFaces"] + calls["MatchingFacesBatch"]
		denied := slices.DeleteFunc(f.aud.Records(), func(r audit.Record) bool { return r.Op != audit.OpDeniedWrite })
		require.Len(t, denied, 1)
		require.Empty(t, denied[0].Subject.FromID, "the record names the kind of edge, not one source")
	}
	require.Equal(t, reads[5], reads[40], "condition reads must not grow with the number of edges")
}

// TestRowGrants_CascadeJudgesEachSource pins that a cascade delete asks about
// every source row of its incoming edges, not once per type. The delete
// grant covers the rows mia reads, so only the edge from the private row is
// refused.
func TestRowGrants_CascadeJudgesEachSource(t *testing.T) {
	t.Parallel()
	f := newRowGrantFixture(t, concBackends[0])
	require.NoError(t, f.st.CreateEntity(t.Context(), initiative("I-target", "team", "draft")))
	for _, from := range []string{"I-open", "I-private"} {
		_, err := f.st.CreateRelation(t.Context(), entity.RelationKey{From: from, Type: "blocks", To: "I-target"}, nil)
		require.NoError(t, err)
	}
	_, err := f.mgr.DeleteEntity(f.ctx, "I-target", true)
	requireForbidden(t, err)
	require.NotContains(t, err.Error(), "I-private", "a hidden source is not named")
	_, err = f.st.GetEntity(t.Context(), entity.Ref{ID: "I-target"})
	require.NoError(t, err)
}
