package appbuild_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/appbuild/backendtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/project"
	"github.com/Sourcehaven-BV/rela/internal/script"
	"github.com/Sourcehaven-BV/rela/internal/storage"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

const applySchema = `version: "1.0"
entities:
  person:
    label: Person
    id_type: manual
    properties:
      name: {type: string}
  project:
    label: Project
    id_prefix: "P-"
    id_type: manual
    properties:
      title: {type: string}
  ticket:
    label: Ticket
    id_prefix: "T-"
    id_type: manual
    properties:
      title: {type: string}
      status: {type: string}
      linked: {type: string}
      a_state: {type: needs_project}
      b_state: {type: needs_approval}
  memo:
    label: Memo
    id_prefix: "M-"
    id_type: manual
    faces:
      draft: {label: Draft}
      published: {label: Published}
    properties:
      linked: {type: string}
types:
  needs_project:
    values: [draft, ready]
    initial: draft
    transitions:
      - {from: draft, to: ready, when: "related(entity, 'in_project')"}
  needs_approval:
    values: [draft, ready]
    initial: draft
    transitions:
      - {from: draft, to: ready, guard: approve}
relations:
  manages: {from: [person], to: [project]}
  in_project: {from: [ticket], to: [project]}
  memo_in: {from: [memo], to: [project]}
  fast_track: {from: [ticket], to: [project]}
  watches: {from: [ticket], to: [project]}
`

const applyTriggers = `triggers:
  mark-linked:
    on: {relation_created: in_project}
    outputs:
      - set: {properties: {linked: "yes"}}
  mark-memo:
    on: {relation_created: memo_in}
    outputs:
      - set: {properties: {linked: "yes"}}
  approve-fast-track:
    on: {relation_created: fast_track}
    outputs:
      - set: {properties: {b_state: ready}}
`

// applyPolicy gives bob no right to update tickets but through a project they
// manage, and carol the permission to approve only there. carol may neither
// add nor remove watches. dave reads
// tickets only through a project.
const applyPolicy = `inherit_roles_through: [in_project, memo_in]
roles:
  filer:
    read: ["*"]
    create: [ticket, memo@draft]
    update: [memo@draft]
  editor:
    read: ["*"]
    create: [ticket]
    update: [ticket]
    delete: [ticket]
    relations:
      ticket:
        - relation: watches
          create: false
          remove: false
  blind:
    read: [project, person]
    create: [ticket]
  manager:
    read: [ticket, memo]
    update: [ticket, memo@published]
    permissions: [approve]
assignments:
  bob: filer
  carol: editor
  dave: blind
role_relations:
  manages:
    confers: manager
    requires_permission: never
`

type noReserved struct{}

func (noReserved) HighestReserved(context.Context, string) (int, error) { return 0, nil }

// applyProject is a project with T-1 and T-2, and P-1, which all
// three manage.
func applyProject(t *testing.T) (svc *appbuild.Services, apply func(user string, ops ...entitymanager.ApplyOp) error) {
	t.Helper()
	svc, apply, _ = auditedApplyProject(t)
	return svc, apply
}

// auditedApplyProject is [applyProject] with the memory sink of its audit log.
func auditedApplyProject(t *testing.T) (
	svc *appbuild.Services, apply func(user string, ops ...entitymanager.ApplyOp) error, sink *audit.Memory,
) {
	t.Helper()
	root := t.TempDir()
	writeMetamodelBody(t, root, applySchema)
	writePolicy(t, root, applyPolicy)
	require.NoError(t, os.WriteFile(filepath.Join(root, "flows.yaml"), []byte(applyTriggers), 0o600))
	fs := storage.NewSafeFS(storage.NewOsFS())
	paths, err := project.Discover(root, fs)
	require.NoError(t, err)
	sink = audit.NewMemory()
	svc, err = appbuild.New(appbuild.Config{
		FS: fs, Paths: paths, ScriptEngine: script.NewEngine(), Audit: sink, DatabaseURL: backendtest.DSN(t),
	}, appbuild.WithReservedIDs(noReserved{}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.Close() })
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		{ID: "bob", Type: "person"},
		{ID: "carol", Type: "person"},
		{ID: "dave", Type: "person"},
		{ID: "P-1", Type: "project"},
		{ID: "T-1", Type: "ticket", Properties: map[string]any{"a_state": "draft", "b_state": "draft"}},
		{ID: "T-2", Type: "ticket"},
		{ID: "M-1", Type: "memo", Face: "published"},
	} {
		require.NoError(t, svc.Store().CreateEntity(ctx, e))
	}
	for _, from := range []string{"bob", "carol", "dave"} {
		_, err = svc.Store().CreateRelation(ctx, entity.RelationKey{From: from, Type: "manages", To: "P-1"}, nil)
		require.NoError(t, err)
	}
	cs, err := entitymanager.NewChangesets(svc.EntityManager())
	require.NoError(t, err)
	return svc, func(user string, ops ...entitymanager.ApplyOp) error {
		for i := range ops {
			ops[i].Seq, ops[i].State = i+1, entitymanager.ChangeSelected
		}
		_, aErr := cs.Apply(flowUser(t, svc, user), entitymanager.ApplyRequest{
			Proposer: audit.Proposal{Changeset: "CS-1", User: "robot"}, Ops: ops,
			Record: func(context.Context, store.Store, []entitymanager.ApplyOutcome) error { return nil },
		})
		return aErr
	}, sink
}

func inProject(kind entitymanager.ChangeKind, from string) entitymanager.ApplyOp {
	return entitymanager.ApplyOp{ChangeOp: entitymanager.ChangeOp{
		Kind: kind, Relation: entity.RelationKey{From: from, Type: "in_project", To: "P-1"},
	}}
}

func setTicket(kind entitymanager.ChangeKind, id string, values map[string]any) entitymanager.ApplyOp {
	op := entitymanager.ApplyOp{ChangeOp: entitymanager.ChangeOp{
		Kind: kind, Type: "ticket", Ref: entity.Ref{ID: id}, Values: values,
	}}
	if kind == entitymanager.ChangePatch {
		op.Base = map[string]any{}
		for name := range values {
			op.Base[name] = "draft"
		}
	}
	return op
}

func seqsOf(t *testing.T, err error) []int {
	t.Helper()
	failed, ok := errors.AsType[*entitymanager.ApplyError](err)
	require.True(t, ok, "want an ApplyError, got %v", err)
	var out []int
	for _, op := range failed.Ops {
		out = append(out, op.Seq)
	}
	return out
}

// TestChangesetApply_RelationGrantsNothing pins that a relation in the
// selection does not give the reviewer the right its own trigger needs.
func TestChangesetApply_RelationGrantsNothing(t *testing.T) {
	svc, apply := applyProject(t)
	_, direct := svc.EntityManager().CreateRelation(flowUser(t, svc, "bob"),
		entity.RelationKey{From: "T-2", Type: "in_project", To: "P-1"}, entity.RelationOptions{})
	err := apply("bob", inProject(entitymanager.ChangeRelate, "T-1"))
	assert.Equal(t, direct == nil, err == nil, "apply answers as the direct write: %v, %v", direct, err)

	err = apply("bob", setTicket(entitymanager.ChangeCreate, "T-9", map[string]any{"title": "New"}),
		inProject(entitymanager.ChangeRelate, "T-9"))
	_, forbidden := errors.AsType[*acl.ForbiddenError](err)
	assert.True(t, forbidden, "got %v", err)
	assert.Equal(t, []int{2}, seqsOf(t, err))

	if !store.TxRollsBack(svc.Store()) {
		return
	}
	draft := setTicket(entitymanager.ChangeCreate, "M-1", nil)
	draft.Type, draft.Ref.Face = "memo", "draft"
	link := inProject(entitymanager.ChangeRelate, "M-1")
	link.Relation.Type = "memo_in"
	err = apply("bob", draft, link)
	_, forbidden = errors.AsType[*acl.ForbiddenError](err)
	assert.True(t, forbidden, "the stored face of a row with a created one: %v", err)
	published, gErr := svc.Store().GetEntity(context.Background(), entity.Ref{ID: "M-1", Face: "published"})
	require.NoError(t, gErr)
	assert.Empty(t, published.Properties["linked"])
}

// TestChangesetApply_Guard pins that a permission is judged on the state from
// before the selection, and a condition on the state after it.
func TestChangesetApply_Guard(t *testing.T) {
	both := map[string]any{"a_state": "ready", "b_state": "ready"}
	approved := map[string]any{"b_state": "ready"}

	t.Run("a relation grants no permission", func(t *testing.T) {
		svc, apply := applyProject(t)
		err := apply("carol", inProject(entitymanager.ChangeRelate, "T-1"), setTicket(entitymanager.ChangePatch, "T-1", both))
		_, forbidden := errors.AsType[*acl.ForbiddenError](err)
		assert.True(t, forbidden, "got %v", err)
		assert.Equal(t, []int{2}, seqsOf(t, err))
		_, gErr := svc.Store().GetRelation(context.Background(),
			entity.RelationKey{From: "T-1", Type: "in_project", To: "P-1"})
		require.ErrorIs(t, gErr, store.ErrNotFound)
	})
	t.Run("nor to the trigger of a created row", func(t *testing.T) {
		svc, apply := applyProject(t)
		if !store.TxRollsBack(svc.Store()) {
			t.Skip("this store has no state from before the transaction")
		}
		fast := inProject(entitymanager.ChangeRelate, "T-9")
		fast.Relation.Type = "fast_track"
		err := apply("carol", setTicket(entitymanager.ChangeCreate, "T-9", map[string]any{"b_state": "draft"}),
			inProject(entitymanager.ChangeRelate, "T-9"), fast)
		require.ErrorContains(t, err, transitions.ErrGuardDenied.Error())
		assert.Equal(t, []int{3}, seqsOf(t, err))
		_, gErr := svc.Store().GetEntity(context.Background(), entity.Ref{ID: "T-9"})
		require.ErrorIs(t, gErr, store.ErrNotFound)
	})
	t.Run("removing a relation takes none away", func(t *testing.T) {
		svc, apply := applyProject(t)
		_, err := svc.Store().CreateRelation(context.Background(),
			entity.RelationKey{From: "T-1", Type: "in_project", To: "P-1"}, nil)
		require.NoError(t, err)
		require.NoError(t, apply("carol",
			setTicket(entitymanager.ChangePatch, "T-1", approved), inProject(entitymanager.ChangeUnrelate, "T-1")))
	})
	t.Run("a condition sees the selection", func(t *testing.T) {
		svc, apply := applyProject(t)
		require.NoError(t, apply("carol", inProject(entitymanager.ChangeRelate, "T-1"),
			setTicket(entitymanager.ChangePatch, "T-1", map[string]any{"a_state": "ready"})))
		e, err := svc.Store().GetEntity(context.Background(), entity.Ref{ID: "T-1"})
		require.NoError(t, err)
		assert.Equal(t, "ready", e.Properties["a_state"])
		assert.Equal(t, "yes", e.Properties["linked"])
	})
}

// TestChangesetApply_UnreadableCreatedRow pins that a trigger on a created row
// that the reviewer could not read without the selection is refused. A silent
// skip would lose its effect.
func TestChangesetApply_UnreadableCreatedRow(t *testing.T) {
	_, apply := applyProject(t)
	err := apply("dave", setTicket(entitymanager.ChangeCreate, "T-9", map[string]any{"title": "New"}),
		inProject(entitymanager.ChangeRelate, "T-9"))
	require.Error(t, err)
	assert.Equal(t, []int{2}, seqsOf(t, err))
}

// TestChangesetApply_RelationRules pins that the `relations:` rules of
// acl.yaml refuse a relate and an unrelate in the apply, through the
// production wiring, with one denied-write record and nothing written.
func TestChangesetApply_RelationRules(t *testing.T) {
	key := entity.RelationKey{From: "T-1", Type: "watches", To: "P-1"}
	for _, tc := range []struct {
		name   string
		kind   entitymanager.ChangeKind
		stored bool
	}{
		{"relate", entitymanager.ChangeRelate, false},
		{"unrelate", entitymanager.ChangeUnrelate, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, apply, sink := auditedApplyProject(t)
			ctx := context.Background()
			if tc.stored {
				_, err := svc.Store().CreateRelation(ctx, key, nil)
				require.NoError(t, err)
			}
			before := len(deniedWrites(t, svc, sink))
			err := apply("carol", entitymanager.ApplyOp{ChangeOp: entitymanager.ChangeOp{Kind: tc.kind, Relation: key}})
			assert.Equal(t, []int{1}, seqsOf(t, err))
			refusal, ok := errors.AsType[*affordances.FieldWriteError](err)
			require.True(t, ok, "want a field write refusal, got %v", err)
			assert.True(t, refusal.RefusesEdge())
			assert.Len(t, deniedWrites(t, svc, sink), before+1)
			_, gErr := svc.Store().GetRelation(ctx, key)
			assert.Equal(t, tc.stored, gErr == nil, "the relation is as it was: %v", gErr)
		})
	}
}

// deniedWrites returns the denied-write records of the audit log.
func deniedWrites(t *testing.T, svc *appbuild.Services, sink *audit.Memory) []audit.Record {
	t.Helper()
	var out []audit.Record
	for _, r := range auditOf(t, svc, sink) {
		if r.Op == audit.OpDeniedWrite {
			out = append(out, r)
		}
	}
	return out
}
