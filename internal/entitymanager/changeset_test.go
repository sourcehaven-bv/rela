package entitymanager_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

const changesetMetaYAML = `
version: "1.0"
entities:
  ticket:
    label: Ticket
    plural: tickets
    id_prefix: "T-"
    id_type: sequential
    properties:
      title: {type: string, required: true}
      status: {type: string, values: [open, done]}
      points: {type: integer}
      cost: {type: decimal}
      code: {type: string, unique: true}
      secret: {type: integer}
      lane: {type: string}
      guarded: {type: string}
      phase: {type: phase}
      steps:
        type: rows
        rows:
          max: 5
          fields:
            text: {type: string}
  vault:
    label: Vault
    plural: vaults
    id_prefix: "V-"
    id_type: manual
    properties:
      title: {type: string}
  note:
    label: Note
    plural: notes
    id_type: manual
    properties:
      title: {type: string}
  page:
    label: Page
    plural: pages
    id_prefix: "P-"
    id_type: manual
    faces:
      draft: {label: Draft}
      published: {label: Published}
    properties:
      title: {type: string}
types:
  phase:
    values: [draft, ready, live]
    initial: draft
    transitions:
      - {from: draft, to: ready}
      - {from: ready, to: live}
relations:
  links:
    label: links
    from: [page]
    to: [ticket]
    scope: content
  depends-on:
    label: depends on
    from: [ticket]
    to: [ticket]
    properties:
      why: {type: string}
  stored-in:
    label: stored in
    from: [ticket]
    to: [vault]
`

const changesetPolicy = `
roles:
  agent:
    read: ["ticket", "page"]
    create: ["ticket", "vault", "note", "page@draft"]
    update: ["ticket", "page@draft"]
    delete: ["ticket", "page@draft"]
  reader:
    read: ["*"]
  publisher:
    read: ["*"]
    create: ["page@draft", "page@published"]
    update: ["page@draft", "page@published"]
assignments:
  alice: agent
  bob: reader
  carol: publisher
`

type reservedIDs map[string]int

func (r reservedIDs) HighestReserved(_ context.Context, prefix string) (int, error) {
	return r[prefix], nil
}

type askedEdgeGate struct {
	mu     sync.Mutex // guards asked
	denied map[string]bool
	asked  []entity.Ref
}

func (g *askedEdgeGate) ask(from *entity.Entity) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, from.Ref())
}

func (g *askedEdgeGate) RelationCreatable(_ context.Context, from *entity.Entity, relType string) (bool, error) {
	g.ask(from)
	return !g.denied["create "+relType], nil
}

func (g *askedEdgeGate) RelationRemovable(_ context.Context, from *entity.Entity, relType string) (bool, error) {
	g.ask(from)
	return !g.denied["remove "+relType], nil
}

type laneTemplater struct{ nopTemplater }

func (laneTemplater) EntityTemplate(_ context.Context, typ, _ string) (*templating.Template, error) {
	if typ != "ticket" {
		return nil, nil //nolint:nilnil // miss is not an error at this layer
	}
	return &templating.Template{Properties: map[string]any{"lane": "inbox"}}, nil
}

type changesetFixture struct {
	st       *countingStore
	mgr      *entitymanager.Manager
	plan     *entitymanager.Changesets
	aud      *audit.Memory
	fields   *recordingGate
	edges    *askedEdgeGate
	reserved reservedIDs
	policy   *acl.Declarative
	// ctx carries the bound identity of the user and the write mode.
	ctx context.Context //nolint:containedctx // the fixture is one request
}

// newChangesetFixture seeds T-1, T-2 (T-1 depends on T-2), V-1, which alice
// may not read, and the page P-1 with both faces.
func newChangesetFixture(t *testing.T, user string, mode writemode.Mode) changesetFixture {
	t.Helper()
	f := newChangesetFixtureWith(t, changesetPolicy, nil)
	ctx := principal.With(context.Background(), principal.Principal{User: user, Tool: principal.ToolMCP})
	f.ctx = entitymanager.BindAs(writemode.With(ctx, mode), t, f.mgr)
	return f
}

// newChangesetFixtureWith is newChangesetFixture with another policy, and
// without an identity on its ctx. A non-nil a replaces the policy.
func newChangesetFixtureWith(t *testing.T, policyYAML string, a acl.ACL) changesetFixture {
	t.Helper()
	mem := memstore.New()
	meta, err := metamodel.Parse([]byte(changesetMetaYAML))
	require.NoError(t, err)
	policy, err := acl.LoadPolicyBytes([]byte(policyYAML))
	require.NoError(t, err)
	d, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(mem), mem,
		acl.WithPrincipalLookup(aclstore.MustNewPrincipalLookup(mem)))
	require.NoError(t, err)
	if a == nil {
		a = d
	}
	f := changesetFixture{
		st: &countingStore{Store: mem}, aud: audit.NewMemory(),
		fields: &recordingGate{denied: map[string]bool{}}, edges: &askedEdgeGate{denied: map[string]bool{}},
		reserved: reservedIDs{}, policy: d,
	}
	machines, err := transitions.CompileTransitions(meta)
	require.NoError(t, err)
	f.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: f.st, Meta: meta, Templater: laneTemplater{}, Audit: f.aud, ACL: a,
		Transitions: machines, FieldGate: f.fields,
		AnchorGuard: entitymanager.NopAnchorGuard{}, ReservedIDs: f.reserved,
		CopyReadGate: entitymanager.AllowAllCopyReadGate{}, CopyVisibility: allowAllCopyVisibility(t, mem),
	})
	require.NoError(t, err)
	f.plan, err = entitymanager.NewChangesets(f.mgr, f.edges)
	require.NoError(t, err)
	for _, e := range []*entity.Entity{
		{ID: "T-1", Type: "ticket", Content: "old body", Properties: map[string]any{
			"title": "One", "points": 3, "code": "A", "secret": "not a number", "status": "open",
			"phase": "draft",
		}},
		{ID: "T-2", Type: "ticket", Properties: map[string]any{"title": "Two", "code": "B"}},
		{ID: "V-1", Type: "vault", Properties: map[string]any{"title": "Hidden"}},
		{ID: "P-1", Type: "page", Face: "draft", Properties: map[string]any{"title": "Draft"}},
		{ID: "P-1", Type: "page", Face: "published", Properties: map[string]any{"title": "Live"}},
		{ID: "P-2", Type: "page", Face: "draft", Properties: map[string]any{"title": "Second"}},
	} {
		require.NoError(t, mem.CreateEntity(context.Background(), e))
	}
	_, err = mem.CreateRelation(context.Background(), edge("T-1", "depends-on", "T-2"), nil)
	require.NoError(t, err)
	f.ctx = context.Background()
	return f
}

func edge(from, typ, to string) entity.RelationKey {
	return entity.RelationKey{From: from, Type: typ, To: to}
}

func row(id string) entity.Ref { return entity.Ref{ID: id} }

// mustPlan plans ops in order as one changeset and returns the last result.
func (f changesetFixture) mustPlan(t *testing.T, ops ...entitymanager.ChangeOp) entitymanager.PlannedOp {
	t.Helper()
	got, err := f.planAll(ops...)
	require.NoError(t, err)
	return got
}

func (f changesetFixture) planAll(ops ...entitymanager.ChangeOp) (entitymanager.PlannedOp, error) {
	var earlier []entitymanager.ChangeOp
	var got entitymanager.PlannedOp
	for i, op := range ops {
		var err error
		if got, err = f.plan.Plan(f.ctx, earlier, op); err != nil {
			return got, err
		}
		got.Op.Seq = i + 1
		earlier = append(earlier, got.Op)
	}
	return got, nil
}

func createTicket(title string) entitymanager.ChangeOp {
	return entitymanager.ChangeOp{
		Kind: entitymanager.ChangeCreate, Type: "ticket", Values: map[string]any{"title": title},
	}
}

func patchOp(id string, set map[string]any) entitymanager.ChangeOp {
	return entitymanager.ChangeOp{Kind: entitymanager.ChangePatch, Ref: row(id), Values: set}
}

func deleteOp(ref entity.Ref) entitymanager.ChangeOp {
	return entitymanager.ChangeOp{Kind: entitymanager.ChangeDelete, Ref: ref}
}

func relateOp(from, typ, to string) entitymanager.ChangeOp {
	return entitymanager.ChangeOp{Kind: entitymanager.ChangeRelate, Relation: edge(from, typ, to)}
}

func unrelateOp(from, typ, to string) entitymanager.ChangeOp {
	return entitymanager.ChangeOp{Kind: entitymanager.ChangeUnrelate, Relation: edge(from, typ, to)}
}

func TestNewChangesets_RejectsMissing(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Live)
	mgr, _ := newPatchManager(t, f.fields)
	_, err := entitymanager.NewChangesets(nil, f.edges)
	require.Error(t, err)
	_, err = entitymanager.NewChangesets(f.mgr, nil)
	require.Error(t, err)
	_, err = entitymanager.NewChangesets(mgr, f.edges)
	require.ErrorContains(t, err, "ReservedIDs")
}

// TestPlan_WritesNothing plans every kind in both write modes: the plan
// succeeds where a live write of a proposing client is refused, and neither
// writes nor records anything.
func TestPlan_WritesNothing(t *testing.T) {
	t.Parallel()
	ops := map[string]entitymanager.ChangeOp{
		"create":      createTicket("New"),
		"patch":       patchOp("T-1", map[string]any{"title": "Uno"}),
		"delete":      deleteOp(row("T-1")),
		"delete face": deleteOp(entity.Ref{ID: "P-1", Face: "draft"}),
		"relate":      relateOp("T-2", "depends-on", "T-1"),
		"unrelate":    unrelateOp("T-1", "depends-on", "T-2"),
	}
	for _, mode := range []writemode.Mode{writemode.Live, writemode.Propose} {
		for name, op := range ops {
			t.Run(mode.String()+"/"+name, func(t *testing.T) {
				t.Parallel()
				f := newChangesetFixture(t, "alice", mode)
				got := f.mustPlan(t, op)
				assert.Equal(t, op.Kind, got.Op.Kind)
				assert.Zero(t, f.st.creates.Load()+f.st.updates.Load()+f.st.deletes.Load())
				assert.Empty(t, f.aud.Records())
			})
		}
	}
}

// TestPlan_RefusesAsTheWriteDoes compares Plan with the ordinary write on
// the same input: both fail, and with the same error type.
func TestPlan_RefusesAsTheWriteDoes(t *testing.T) {
	t.Parallel()
	forbidden := func(err error) bool {
		var e *acl.ForbiddenError
		return errors.As(err, &e)
	}
	is := func(target error) func(error) bool {
		return func(err error) bool { return errors.Is(err, target) }
	}
	invalid := func(err error) bool {
		var e *entitymanager.ValidationError
		return errors.As(err, &e)
	}
	gated := func(err error) bool { return strings.Contains(err.Error(), "guarded") }
	tests := []struct {
		name, user string
		op         entitymanager.ChangeOp
		want       func(error) bool
	}{
		{"create without a grant", "bob", createTicket("x"), forbidden},
		{"patch without a grant", "bob", patchOp("T-1", map[string]any{"title": "x"}), forbidden},
		{"delete without a grant", "bob", deleteOp(row("T-1")), forbidden},
		{"relate without a grant", "bob", relateOp("T-2", "depends-on", "T-1"), forbidden},
		{"unrelate without a grant", "bob", unrelateOp("T-1", "depends-on", "T-2"), forbidden},
		{"patch a missing row", "alice", patchOp("T-99", map[string]any{"title": "x"}), is(entitymanager.ErrEntityNotFound)},
		{"patch a hidden row", "alice", patchOp("V-1", map[string]any{"title": "x"}), is(entitymanager.ErrEntityNotFound)},
		{"delete a missing row", "alice", deleteOp(row("T-99")), is(entitymanager.ErrEntityNotFound)},
		{"delete a hidden row", "alice", deleteOp(row("V-1")), is(entitymanager.ErrEntityNotFound)},
		{"delete a missing edge", "alice", unrelateOp("T-2", "depends-on", "T-1"), is(store.ErrNotFound)},
		{"relate to a missing row", "alice", relateOp("T-1", "depends-on", "T-99"), is(entitymanager.ErrEntityNotFound)},
		{"relate to a hidden row", "alice", relateOp("T-1", "stored-in", "V-1"), is(entitymanager.ErrEntityNotFound)},
		{"relate twice", "alice", relateOp("T-1", "depends-on", "T-2"), is(entitymanager.ErrRelationAlreadyExists)},
		{"a taken unique value", "alice", patchOp("T-1", map[string]any{"code": "B"}), invalid},
		{"a transition that skips a step", "alice", patchOp("T-1", map[string]any{"phase": "live"}),
			is(transitions.ErrIllegalTransition)},
		{"an entry past the initial value", "alice", entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "ticket", Values: map[string]any{"title": "x", "phase": "live"},
		}, is(transitions.ErrIllegalEntry)},
		{"a relation between the wrong types", "carol", relateOp("V-1", "depends-on", "T-1"), forbidden},
		{"a field the gate refuses", "alice", patchOp("T-1", map[string]any{"guarded": "x"}), gated},
		{"a field the gate refuses on create", "alice", entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "ticket", Values: map[string]any{"title": "x", "guarded": "x"},
		}, gated},
		{"a custom id", "alice", entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "ticket", Ref: row("T-77"), Values: map[string]any{"title": "x"},
		}, func(err error) bool {
			return strings.Contains(err.Error(), "T-77")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newChangesetFixture(t, tc.user, writemode.Live)
			f.fields.denied["guarded"] = true
			_, planErr := f.planAll(tc.op)
			require.Error(t, planErr)
			assert.Truef(t, tc.want(planErr), "plan: %T %v", planErr, planErr)
			assert.Empty(t, f.aud.Records(), "a plan records nothing")
			writeErr := f.write(tc.op)
			require.Error(t, writeErr)
			assert.Truef(t, tc.want(writeErr), "write: %T %v", writeErr, writeErr)
		})
	}
}

// write performs op as an ordinary write.
func (f changesetFixture) write(op entitymanager.ChangeOp) error {
	m := entitymanager.FieldGated(f.mgr)
	var err error
	switch op.Kind {
	case entitymanager.ChangeCreate:
		_, err = m.CreateEntity(f.ctx, &entity.Entity{Type: op.Type, Properties: op.Values},
			entity.CreateOptions{ID: op.Ref.ID})
	case entitymanager.ChangePatch:
		_, err = m.PatchEntity(f.ctx, op.Ref.ID, entity.Patch{Properties: op.Values})
	case entitymanager.ChangeDelete:
		_, err = m.DeleteEntity(f.ctx, op.Ref.ID, true)
	case entitymanager.ChangeRelate:
		_, err = m.CreateRelation(f.ctx, op.Relation, entity.RelationOptions{Properties: op.Values})
	case entitymanager.ChangeUnrelate:
		err = m.DeleteRelation(f.ctx, op.Relation)
	}
	return err
}

// TestPlan_HiddenEqualsMissing pins that a plan is no way to learn that a
// row exists.
func TestPlan_HiddenEqualsMissing(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	pairs := map[string][2]entitymanager.ChangeOp{
		"patch":     {patchOp("V-1", map[string]any{"title": "x"}), patchOp("V-2", map[string]any{"title": "x"})},
		"delete":    {deleteOp(row("V-1")), deleteOp(row("V-2"))},
		"relate to": {relateOp("T-1", "stored-in", "V-1"), relateOp("T-1", "stored-in", "V-2")},
		"from":      {relateOp("V-1", "depends-on", "T-1"), relateOp("V-2", "depends-on", "T-1")},
		"unrelate":  {unrelateOp("T-1", "stored-in", "V-1"), unrelateOp("T-1", "stored-in", "V-2")},
	}
	for name, pair := range pairs {
		_, hidden := f.planAll(pair[0])
		_, missing := f.planAll(pair[1])
		require.Error(t, hidden, name)
		require.Error(t, missing, name)
		assert.Equal(t, fmt.Sprintf("%T", missing), fmt.Sprintf("%T", hidden), name)
		assert.Equal(t, redactID(missing.Error()), redactID(hidden.Error()), name)
	}
}

func redactID(s string) string {
	out := []byte(s)
	for i := range len(out) - 2 {
		if out[i] == 'V' && out[i+1] == '-' {
			out[i+2] = '#'
		}
	}
	return string(out)
}

func TestPlan_Patch(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	body := "new body"
	got := f.mustPlan(t, entitymanager.ChangeOp{
		Kind: entitymanager.ChangePatch, Ref: row("T-1"),
		Values: map[string]any{"points": 5, "cost": 1.5, "lane": "now"}, Unset: []string{"status"}, Content: &body,
	})
	assert.Equal(t, "ticket", got.Op.Type)
	assert.Equal(t, map[string]any{"points": 5, "cost": "1.5", "lane": "now"}, got.Op.Values, "values are normalized")
	assert.Equal(t, map[string]any{"points": 3, "status": "open"}, got.Base,
		"the base holds the named properties only; lane was not set")
	require.NotNil(t, got.BaseContent)
	assert.Equal(t, "old body", *got.BaseContent)
	assert.Empty(t, got.BaseVersion)
	for _, w := range got.Warnings {
		assert.NotContains(t, w.Detail+w.Path, "secret", "a finding on another property is left out")
	}
}

func TestPlan_WarnsAboutNamedProperty(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	got := f.mustPlan(t, patchOp("T-1", map[string]any{"points": "many"}))
	assert.NotEmpty(t, got.Warnings)
	got = f.mustPlan(t, patchOp("T-1", map[string]any{"title": "x"}))
	assert.Empty(t, got.Warnings, "the bad secret value is not this op's")
}

func TestPlan_SecondPatchBuildsOnFirst(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	got := f.mustPlan(t,
		patchOp("T-1", map[string]any{"title": "Uno", "code": "C"}), patchOp("T-1", map[string]any{"title": "Eins"}))
	assert.Equal(t, map[string]any{"title": "Uno"}, got.Base)
	assert.Equal(t, map[string]any{"title": "Eins"}, got.Op.Values)
	assert.Empty(t, got.Needs)
}

func TestPlan_CreateAllocatesIDs(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	first := f.mustPlan(t, createTicket("a"))
	assert.Equal(t, "T-003", padded(first.Op.Ref.ID))
	second := f.mustPlan(t, createTicket("a"), createTicket("b"))
	assert.Equal(t, "T-004", padded(second.Op.Ref.ID), "an earlier op holds the first free id")
	assert.Equal(t, map[string]any{"title": "a"}, first.Op.Values, "the template applies when the op is applied")

	f.reserved["T"], f.reserved["T-"] = 8, 8
	third := f.mustPlan(t, createTicket("c"))
	assert.Equal(t, "T-009", padded(third.Op.Ref.ID), "another proposal holds T-8")

	live := newChangesetFixture(t, "alice", writemode.Live)
	live.reserved["T"], live.reserved["T-"] = 8, 8
	res, err := live.mgr.CreateEntity(live.ctx,
		&entity.Entity{Type: "ticket", Properties: map[string]any{"title": "x"}}, entity.CreateOptions{})
	require.NoError(t, err)
	assert.Equal(t, "T-009", padded(res.Entity.ID), "a live create skips reserved ids too")
}

// padded writes the number of a T- id with three digits.
func padded(id string) string {
	digits := id[len("T-"):]
	for len(digits) < 3 {
		digits = "0" + digits
	}
	return "T-" + digits
}

func TestPlan_ManualID(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	vault := func(id string) entitymanager.ChangeOp {
		return entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "vault", Ref: row(id), Values: map[string]any{"title": "x"},
		}
	}
	assert.Equal(t, "V-9", f.mustPlan(t, vault("V-9")).Op.Ref.ID)
	for name, ops := range map[string][]entitymanager.ChangeOp{
		"stored":             {vault("V-1")},
		"stored, other case": {vault("v-1")},
		"planned":            {vault("V-9"), vault("V-9")},
	} {
		_, err := f.planAll(ops...)
		require.ErrorIs(t, err, entitymanager.ErrEntityAlreadyExists, name)
	}
}

// TestPlan_ChosenIDIsNotReserved pins that a proposer cannot move the
// numbering of generated ids with an id of their own choice.
func TestPlan_ChosenIDIsNotReserved(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	note := func(id string) entitymanager.ChangeOp {
		return entitymanager.ChangeOp{Kind: entitymanager.ChangeCreate, Type: "note", Ref: row(id), Generated: true}
	}
	assert.False(t, f.mustPlan(t, note("T-999999")).Op.Generated, "the caller cannot claim it")
	next := f.mustPlan(t, note("T-999999"), createTicket("a"))
	assert.Equal(t, "T-003", next.Op.Ref.ID)
	assert.True(t, next.Op.Generated)
	_, err := f.planAll(note("T-003"), createTicket("a"))
	require.ErrorIs(t, err, entitymanager.ErrEntityAlreadyExists)
}

func pageOp(kind entitymanager.ChangeKind, id, face, title string) entitymanager.ChangeOp {
	return entitymanager.ChangeOp{
		Kind: kind, Type: "page", Ref: entity.Ref{ID: id, Face: entity.Face(face)}, Values: map[string]any{"title": title},
	}
}

// TestPlan_Faces pins that a planned face of an entity does not stand for its
// other faces.
func TestPlan_Faces(t *testing.T) {
	t.Parallel()
	const create, patch = entitymanager.ChangeCreate, entitymanager.ChangePatch
	f := newChangesetFixture(t, "carol", writemode.Propose)

	got := f.mustPlan(t, pageOp(create, "P-2", "published", "b"), pageOp(patch, "P-2", "draft", "c"))
	assert.Equal(t, map[string]any{"title": "Second"}, got.Base, "the stored face is patched, not the planned one")
	assert.Empty(t, got.Needs)
	f.mustPlan(t, pageOp(create, "P-9", "published", "b"), pageOp(create, "P-9", "draft", "c"))

	_, err := f.planAll(pageOp(create, "P-9", "draft", "b"), pageOp(create, "P-9", "draft", "c"))
	require.ErrorIs(t, err, entitymanager.ErrEntityAlreadyExists)
	_, err = f.planAll(pageOp(create, "P-9", "draft", "b"), pageOp(patch, "P-9", "published", "c"))
	require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)

	links := func(face string) entitymanager.ChangeOp {
		return entitymanager.ChangeOp{Kind: entitymanager.ChangeRelate, Relation: entity.RelationKey{
			From: "P-9", FromFace: entity.Face(face), Type: "links", To: "T-1",
		}}
	}
	got = f.mustPlan(t, pageOp(create, "P-9", "draft", "b"), links("draft"))
	assert.Equal(t, []int{1}, got.Needs)
	_, err = f.planAll(pageOp(create, "P-9", "draft", "b"), links("published"))
	require.Error(t, err, "no op creates that face")
}

// TestPlan_AddsFace: only a caller who can read the entity gets the mark on a
// create of another face. Without it the op looks as it does after a delete.
func TestPlan_AddsFace(t *testing.T) {
	t.Parallel()
	const create = entitymanager.ChangeCreate
	sees, blind := newChangesetFixture(t, "carol", writemode.Propose), newChangesetFixtureWith(t, `
roles: {agent: {read: [ticket], create: ["page@published"]}}
assignments: {alice: agent}
`, nil)
	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolMCP})
	blind.ctx = entitymanager.BindAs(writemode.With(ctx, writemode.Propose), t, blind.mgr)

	assert.True(t, sees.mustPlan(t, pageOp(create, "P-2", "published", "x")).Op.AddsFace)
	assert.False(t, sees.mustPlan(t, pageOp(create, "P-9", "published", "x")).Op.AddsFace)
	assert.False(t, sees.mustPlan(t, pageOp(create, "P-9", "draft", "x"), pageOp(create, "P-9", "published", "x")).Op.AddsFace,
		"the other face is not stored")
	assert.False(t, blind.mustPlan(t, pageOp(create, "P-2", "published", "x")).Op.AddsFace)
	lie := pageOp(create, "P-9", "published", "x")
	lie.AddsFace = true
	assert.False(t, sees.mustPlan(t, lie).Op.AddsFace, "the caller does not set it")
}

// TestPlan_Origin: an op names the create that it builds on, and nothing when
// its row is stored.
func TestPlan_Origin(t *testing.T) {
	t.Parallel()
	const create, patch = entitymanager.ChangeCreate, entitymanager.ChangePatch
	f := newChangesetFixture(t, "carol", writemode.Propose)
	lie := pageOp(patch, "P-2", "draft", "x")
	lie.Origin, lie.ToOrigin = 7, 7
	got := f.mustPlan(t, lie).Op
	assert.Equal(t, []int{0, 0}, []int{got.Origin, got.ToOrigin}, "the caller does not set it")

	got = f.mustPlan(t, pageOp(create, "P-9", "draft", "a"), pageOp(create, "P-9", "published", "b"),
		pageOp(patch, "P-9", "published", "c")).Op
	assert.Equal(t, 2, got.Origin)

	added := f.mustPlan(t, pageOp(create, "P-2", "published", "seen")).Op
	again := added
	added.Seq, again.Seq, again.AddsFace = 1, 2, false
	first := pageOp(patch, "P-2", "published", "on the first")
	first.Seq, first.Origin = 3, 1
	planned, err := f.plan.Plan(f.ctx, []entitymanager.ChangeOp{added, again, first},
		pageOp(patch, "P-2", "published", "x"))
	require.NoError(t, err)
	assert.Equal(t, 2, planned.Op.Origin, "the last create of the row")
	assert.Equal(t, []int{2}, planned.Needs)
	assert.Equal(t, map[string]any{"title": "seen"}, planned.Base, "not what a patch of the other one gives")

	other := pageOp(patch, "P-2", "draft", "on a create that is gone")
	other.Seq, other.Origin = 2, 1
	planned, err = f.plan.Plan(f.ctx, []entitymanager.ChangeOp{other}, pageOp(patch, "P-2", "draft", "x"))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"title": "Second"}, planned.Base)

	alice := newChangesetFixture(t, "alice", writemode.Propose)
	got = alice.mustPlan(t, createTicket("a"), createTicket("b"), relateOp("T-003", "depends-on", "T-004")).Op
	assert.Equal(t, []int{1, 2}, []int{got.Origin, got.ToOrigin})
	got = alice.mustPlan(t, createTicket("a"), relateOp("T-2", "depends-on", "T-1")).Op
	assert.Equal(t, []int{0, 0}, []int{got.Origin, got.ToOrigin})
}

// TestDeleteFace_HiddenEqualsMissing: both a write and a plan name the face they
// were asked for, whether it is hidden or not there.
func TestDeleteFace_HiddenEqualsMissing(t *testing.T) {
	t.Parallel()
	f := newChangesetFixtureWith(t, `
roles: {agent: {read: [ticket]}}
assignments: {alice: agent}
`, nil)
	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolMCP})
	ctx = entitymanager.BindAs(ctx, t, f.mgr)
	f.ctx = writemode.With(ctx, writemode.Propose)
	for _, id := range []string{"P-2", "P-9"} {
		_, err := f.mgr.DeleteEntityFace(ctx, id, "draft", true)
		require.ErrorIs(t, err, entitymanager.ErrEntityNotFound)
		require.EqualError(t, err, "entity not found: "+id+"@draft")
		_, err = f.planAll(deleteOp(entity.Ref{ID: id, Face: "draft"}))
		require.EqualError(t, err, "entity not found: "+id+"@draft")
	}
}

func TestChangesets_Readable(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	want := map[entity.Ref]bool{
		row("T-1"): true, row("P-1"): true, {ID: "P-1", Face: "draft"}: true, {ID: "P-1", Face: "published"}: true,
	}
	refs := []entity.Ref{row("V-1"), row("V-2"), row("T-404"), {ID: "P-2", Face: "published"}}
	for ref := range want {
		refs = append(refs, ref)
	}
	got, err := f.plan.Readable(f.ctx, refs)
	require.NoError(t, err)
	for _, ref := range refs {
		assert.Equal(t, want[ref], got[ref], ref.String())
	}
	got, err = f.plan.Readable(f.ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestPlan_UniqueAcrossOps(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	withCode := func(code string) entitymanager.ChangeOp {
		op := createTicket("x")
		op.Values["code"] = code
		return op
	}
	f.mustPlan(t, withCode("Y"), withCode("Z"))
	_, err := f.planAll(withCode("Z"), withCode("Z"))
	requireRefused(t, err, "two creates")
	_, err = f.planAll(withCode("Z"), patchOp("T-1", map[string]any{"code": "Z"}))
	requireRefused(t, err, "a create and a patch")
	f.mustPlan(t, withCode("Z"), patchOp("T-1", map[string]any{"code": "Z2"}), patchOp("T-1", map[string]any{"title": "x"}))
}

// TestPlan_ClientRights plans with rights that come from the client, the
// deployment or the identity, not from a role.
func TestPlan_ClientRights(t *testing.T) {
	t.Parallel()
	patch, del := patchOp("T-1", map[string]any{"title": "x"}), deleteOp(row("T-1"))

	t.Run("ceiling", func(t *testing.T) {
		t.Parallel()
		f := newChangesetFixtureWith(t, changesetPolicy+`
client_baselines:
  agents: {applies_to: [agent], writes: propose, deny_delete: [ticket]}
`, nil)
		p := principal.VerifiedFrom("alice", principal.ToolMCP, principal.Claims{PrincipalType: "agent"})
		f.ctx = entitymanager.BindAs(principal.With(f.ctx, p), t, f.mgr)
		f.mustPlan(t, patch)
		requireForbidden(t, f.write(patch))
		_, err := f.planAll(del)
		requireForbidden(t, err)
	})
	t.Run("read only", func(t *testing.T) {
		t.Parallel()
		f := newChangesetFixtureWith(t, changesetPolicy, acl.ReadOnlyACL{})
		_, err := f.planAll(patch)
		requireForbidden(t, err)
	})
	t.Run("unmatched principal", func(t *testing.T) {
		t.Parallel()
		f := newChangesetFixtureWith(t,
			"unmatched_principal: reject\nuser_entity_type: vault\nprincipal_property: title\n"+changesetPolicy, nil)
		p := principal.VerifiedFrom("alice", principal.ToolMCP, principal.Claims{})
		ctx := principal.With(f.ctx, p)
		f.ctx = acltest.Bind(ctx, t, f.policy)
		f.mustPlan(t, patch)
		f.ctx = acltest.BindVerified(ctx, t, f.policy)
		_, err := f.planAll(patch)
		requireForbidden(t, err)
	})
}

// TestPlan_LargestChangeset plans the last op of a full changeset, with the
// most values the changeset store takes per op.
func TestPlan_LargestChangeset(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	names := make([]string, 0, proposals.MaxValues)
	for i := range proposals.MaxValues {
		names = append(names, fmt.Sprintf("extra-%d", i))
	}
	earlier := make([]entitymanager.ChangeOp, 0, proposals.MaxOps-1)
	for i := range proposals.MaxOps - 1 {
		earlier = append(earlier, entitymanager.ChangeOp{
			Seq: i + 1, Kind: entitymanager.ChangePatch, Type: "ticket", Ref: row("T-1"), Unset: names,
		})
	}
	start := time.Now()
	_, err := f.plan.Plan(f.ctx, earlier, patchOp("T-1", map[string]any{"title": "x"}))
	require.NoError(t, err)
	assert.Less(t, time.Since(start), 10*time.Second, "the cost must not grow with the square of the input")
}

// TestPlannedOp_JSONHidesBaseVersion: the version is a hash of hidden values
// too, so a handler that encodes the op must not send it.
func TestPlannedOp_JSONHidesBaseVersion(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	got := f.mustPlan(t, deleteOp(row("T-1")))
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), got.BaseVersion)
}

func TestPlan_Transitions(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	_, err := f.planAll(patchOp("T-1", map[string]any{"phase": "live"}))
	require.ErrorIs(t, err, transitions.ErrIllegalTransition)
	f.mustPlan(t, patchOp("T-1", map[string]any{"phase": "ready"}))
	entry := createTicket("x")
	entry.Values["phase"] = "live"
	_, err = f.planAll(entry)
	require.ErrorIs(t, err, transitions.ErrIllegalEntry)
}

func TestPlan_RowOps(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	add := func(text string) entitymanager.ChangeOp {
		return entitymanager.ChangeOp{Kind: entitymanager.ChangePatch, Ref: row("T-1"), Rows: map[string][]entity.RowOp{
			"steps": {{Op: entity.RowInsert, Values: map[string]any{"text": text}}},
		}}
	}
	got := f.mustPlan(t, add("one"), add("two"))
	assert.Empty(t, got.Op.Rows, "row ops are stored as the value they give")
	rows, ok := metamodel.RowsOf(got.Op.Values["steps"])
	require.True(t, ok)
	assert.Len(t, rows, 2)
	before, ok := metamodel.RowsOf(got.Base["steps"])
	require.True(t, ok)
	assert.Len(t, before, 1)

	clash := add("three")
	clash.Unset = []string{"steps"}
	_, first := f.planAll(clash)
	require.Error(t, first)
	_, later := f.planAll(add("one"), clash)
	require.EqualError(t, later, first.Error(), "an earlier op does not change the verdict")
}

func TestPlan_SecondBodyPatch(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	body := func(s string) entitymanager.ChangeOp {
		return entitymanager.ChangeOp{Kind: entitymanager.ChangePatch, Ref: row("T-1"), Content: &s}
	}
	got := f.mustPlan(t, body("first"), body("second"))
	require.NotNil(t, got.BaseContent)
	assert.Equal(t, "first", *got.BaseContent)
}

func TestPlan_RefusesBadShape(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	body := "x"
	unset := createTicket("x")
	unset.Unset = []string{"title"}
	withType := relateOp("T-2", "depends-on", "T-1")
	withType.Type = "ticket"
	variant := patchOp("T-1", map[string]any{"title": "x"})
	variant.Variant = "v"
	edged := patchOp("T-1", map[string]any{"title": "x"})
	edged.Relation = edge("T-1", "depends-on", "T-2")
	deleted := deleteOp(row("T-1"))
	deleted.Content = &body
	for name, op := range map[string]entitymanager.ChangeOp{
		"create with unset": unset, "relate with type": withType, "patch with variant": variant,
		"patch with relation": edged, "delete with body": deleted,
		"face in id":        patchOp("P-1@draft", map[string]any{"title": "x"}),
		"face in source id": relateOp("P-1@draft", "links", "T-1"),
		"face in target id": relateOp("T-1", "depends-on", "P-1@draft"),
	} {
		_, err := f.planAll(op)
		require.ErrorContains(t, err, "entitymanager: Plan:", name)
	}
}

func TestPlan_TypeMismatch(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	_, err := f.planAll(entitymanager.ChangeOp{Kind: entitymanager.ChangeCreate, Type: "note", Ref: row("P-1")})
	require.ErrorIs(t, err, entitymanager.ErrEntityAlreadyExists)
}

func TestPlan_BuildsOnPlannedCreate(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	created := f.mustPlan(t, createTicket("a"))
	created.Op.Seq = 4
	id := created.Op.Ref.ID
	plan := func(op entitymanager.ChangeOp, earlier ...entitymanager.ChangeOp) (entitymanager.PlannedOp, error) {
		return f.plan.Plan(f.ctx, append([]entitymanager.ChangeOp{created.Op}, earlier...), op)
	}

	got, err := plan(patchOp(id, map[string]any{"title": "b", "cost": 2.5}))
	require.NoError(t, err)
	assert.Equal(t, []int{4}, got.Needs)
	assert.Equal(t, map[string]any{"title": "a"}, got.Base)
	assert.Equal(t, map[string]any{"title": "b", "cost": "2.5"}, got.Op.Values)

	next, err := plan(patchOp(id, map[string]any{"title": "c"}), got.Op)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"title": "b"}, next.Base)

	_, err = plan(entitymanager.ChangeOp{Kind: entitymanager.ChangePatch, Ref: row(id), Unset: []string{"lane"}})
	requireRefused(t, err, "a template value comes back when the create is applied")

	for _, op := range []entitymanager.ChangeOp{relateOp(id, "depends-on", "T-1"), relateOp("T-1", "depends-on", id)} {
		op.Values = map[string]any{"why": "x"}
		got, err = plan(op)
		require.NoError(t, err)
		assert.Equal(t, []int{4}, got.Needs)
	}
	require.NotNil(t, f.fields.relSource)

	f.edges.denied["create depends-on"] = true
	_, err = plan(relateOp(id, "depends-on", "T-1"))
	requireForbidden(t, err)
}

func requireRefused(t *testing.T, err error, why string) {
	t.Helper()
	var refused *entitymanager.PlanRefusedError
	require.ErrorAs(t, err, &refused, why)
}

func requireForbidden(t *testing.T, err error) {
	t.Helper()
	var denied *acl.ForbiddenError
	require.ErrorAs(t, err, &denied)
}

func TestPlan_RefusesCombinations(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	del, rel := deleteOp(row("T-1")), relateOp("T-2", "depends-on", "T-1")
	patch := patchOp("T-1", map[string]any{"title": "x"})
	for name, ops := range map[string][]entitymanager.ChangeOp{
		"patch after delete":       {del, patch},
		"relate from after delete": {del, relateOp("T-1", "depends-on", "T-1")},
		"relate to after delete":   {del, rel},
		"unrelate after delete":    {del, unrelateOp("T-1", "depends-on", "T-2")},
		"delete twice":             {del, del},
		"delete after patch":       {patch, del},
		"delete after relate":      {rel, del},
		"relate twice":             {rel, rel},
		"relate then remove":       {rel, unrelateOp("T-2", "depends-on", "T-1")},
	} {
		_, err := f.planAll(ops...)
		requireRefused(t, err, name)
	}
	created := f.mustPlan(t, createTicket("a"))
	_, err := f.plan.Plan(f.ctx, []entitymanager.ChangeOp{created.Op}, deleteOp(created.Op.Ref))
	requireRefused(t, err, "delete of a planned create")
}

func TestPlan_Delete(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	got := f.mustPlan(t, deleteOp(row("T-1")))
	assert.Equal(t, "ticket", got.Op.Type)
	assert.True(t, got.TakesRelations)
	require.NotEmpty(t, got.BaseVersion)
	assert.LessOrEqual(t, len(got.BaseVersion), 128)

	e, err := f.st.GetEntity(context.Background(), row("T-1"))
	require.NoError(t, err)
	e.SetString("secret", "other")
	require.NoError(t, f.st.Store.UpdateEntity(context.Background(), e))
	assert.NotEqual(t, got.BaseVersion, f.mustPlan(t, deleteOp(row("T-1"))).BaseVersion, "any change counts")

	unlinked := f.mustPlan(t, deleteOp(entity.Ref{ID: "P-2", Face: "draft"}))
	assert.False(t, unlinked.TakesRelations, "it has no relations")
	for _, id := range []string{"P-1", "P-2"} {
		_, err = f.st.CreateRelation(context.Background(),
			entity.RelationKey{From: id, FromFace: "draft", Type: "links", To: "T-2"}, nil)
		require.NoError(t, err)
	}
	face := f.mustPlan(t, deleteOp(entity.Ref{ID: "P-1", Face: "draft"}))
	assert.False(t, face.TakesRelations, "another face stays")
	assert.Equal(t, got.Warnings, face.Warnings, "the warning says nothing about the entity at hand")
	require.Len(t, face.Warnings, 1)
	last := f.mustPlan(t, deleteOp(entity.Ref{ID: "P-2", Face: "draft"}))
	assert.True(t, last.TakesRelations, "the last face takes the entity")
	assert.Equal(t, face.Warnings, last.Warnings)
	_, err = f.planAll(deleteOp(entity.Ref{ID: "P-1", Face: "published"}))
	requireForbidden(t, err)
	_, err = f.planAll(deleteOp(row("P-1")))
	requireForbidden(t, err)
	_, err = f.planAll(deleteOp(row("P-2")))
	requireRefused(t, err, "each face by itself")
}

// TestPlan_RelationContent: the body of a proposed relation is part of the op
// to store.
func TestPlan_RelationContent(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	op, body := relateOp("T-2", "depends-on", "T-1"), "because"
	op.Content, op.Values = &body, map[string]any{"why": "x"}
	got := f.mustPlan(t, op)
	require.NotNil(t, got.Op.Content)
	assert.Equal(t, "because", *got.Op.Content)
	assert.Equal(t, op.Values, got.Op.Values)
}

func TestWantsWriteToken(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Live)
	assert.False(t, entitymanager.WantsWriteToken(f.ctx))
	tags, err := entitymanager.NewVersionTags(f.mgr, nil, nil)
	require.NoError(t, err)
	view := func(context.Context, entity.Ref) (*entity.Entity, error) { return nil, store.ErrNotFound }
	for _, expect := range []store.EntityVersion{"", "v1"} {
		ctx, _ := tags.WriteAsSeen(f.ctx, expect, view)
		assert.True(t, entitymanager.WantsWriteToken(ctx), "expect %q", expect)
	}
}

func TestPlan_AsksTheGates(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	f.fields.denied["secret"], f.fields.denied["why"] = true, true
	body := "x"
	withBody := entitymanager.ChangeOp{Kind: entitymanager.ChangePatch, Ref: row("T-1"), Content: &body}
	f.fields.contentDenied = true
	secret := createTicket("a")
	secret.Values["secret"] = 1
	for name, op := range map[string]entitymanager.ChangeOp{
		"create": secret,
		"patch":  patchOp("T-1", map[string]any{"secret": 1}),
		"unset":  {Kind: entitymanager.ChangePatch, Ref: row("T-1"), Unset: []string{"secret"}},
		"body":   withBody,
	} {
		_, err := f.planAll(op)
		require.Error(t, err, name)
	}

	f.edges.denied["create depends-on"], f.edges.denied["remove depends-on"] = true, true
	_, err := f.planAll(relateOp("T-2", "depends-on", "T-1"))
	requireForbidden(t, err)
	_, err = f.planAll(unrelateOp("T-1", "depends-on", "T-2"))
	requireForbidden(t, err)
	assert.Equal(t, []entity.Ref{row("T-2"), row("T-1")}, f.edges.asked, "each edge is judged on its source")
}

func TestPlan_UnknownKind(t *testing.T) {
	t.Parallel()
	f := newChangesetFixture(t, "alice", writemode.Propose)
	_, err := f.planAll(entitymanager.ChangeOp{Kind: "rename"})
	require.ErrorContains(t, err, "unknown kind")
}
