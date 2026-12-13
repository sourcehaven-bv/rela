package entitymanager_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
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
  vault:
    label: Vault
    plural: vaults
    id_prefix: "V-"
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
relations:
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
    create: ["ticket", "vault", "page@draft"]
    update: ["ticket", "page@draft"]
    delete: ["ticket", "page@draft"]
  reader:
    read: ["*"]
assignments:
  alice: agent
  bob: reader
`

type reservedIDs map[string]int

func (r reservedIDs) HighestReserved(_ context.Context, prefix string) (int, error) {
	return r[prefix], nil
}

type askedEdgeGate struct {
	denied map[string]bool
	asked  []entity.Ref
}

func (g *askedEdgeGate) RelationCreatable(_ context.Context, from *entity.Entity, relType string) (bool, error) {
	g.asked = append(g.asked, from.Ref())
	return !g.denied["create "+relType], nil
}

func (g *askedEdgeGate) RelationRemovable(_ context.Context, from *entity.Entity, relType string) (bool, error) {
	g.asked = append(g.asked, from.Ref())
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
	// ctx carries the bound identity of the user and the write mode.
	ctx context.Context //nolint:containedctx // the fixture is one request
}

// newChangesetFixture seeds T-1, T-2 (T-1 depends on T-2), V-1, which alice
// may not read, and the page P-1 with both faces.
func newChangesetFixture(t *testing.T, user string, mode writemode.Mode) changesetFixture {
	t.Helper()
	mem := memstore.New()
	meta, err := metamodel.Parse([]byte(changesetMetaYAML))
	require.NoError(t, err)
	policy, err := acl.LoadPolicyBytes([]byte(changesetPolicy))
	require.NoError(t, err)
	d, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(mem), mem)
	require.NoError(t, err)
	f := changesetFixture{
		st: &countingStore{Store: mem}, aud: audit.NewMemory(),
		fields: &recordingGate{denied: map[string]bool{}}, edges: &askedEdgeGate{denied: map[string]bool{}},
		reserved: reservedIDs{},
	}
	f.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: f.st, Meta: meta, Templater: laneTemplater{}, Audit: f.aud, ACL: d,
		Transitions: transitions.NoTransitions(), FieldGate: f.fields,
		AnchorGuard: entitymanager.NopAnchorGuard{}, ReservedIDs: f.reserved,
		CopyReadGate: entitymanager.AllowAllCopyReadGate{}, CopyVisibility: allowAllCopyVisibility(t, mem),
	})
	require.NoError(t, err)
	f.plan, err = entitymanager.NewChangesets(f.mgr, f.edges)
	require.NoError(t, err)
	for _, e := range []*entity.Entity{
		{ID: "T-1", Type: "ticket", Content: "old body", Properties: map[string]any{
			"title": "One", "points": 3, "code": "A", "secret": "not a number", "status": "open",
		}},
		{ID: "T-2", Type: "ticket", Properties: map[string]any{"title": "Two", "code": "B"}},
		{ID: "V-1", Type: "vault", Properties: map[string]any{"title": "Hidden"}},
		{ID: "P-1", Type: "page", Face: "draft", Properties: map[string]any{"title": "Draft"}},
		{ID: "P-1", Type: "page", Face: "published", Properties: map[string]any{"title": "Live"}},
	} {
		require.NoError(t, mem.CreateEntity(context.Background(), e))
	}
	_, err = mem.CreateRelation(context.Background(), edge("T-1", "depends-on", "T-2"), nil)
	require.NoError(t, err)
	ctx := principal.With(context.Background(), principal.Principal{User: user, Tool: principal.ToolMCP})
	f.ctx = entitymanager.BindAs(writemode.With(ctx, mode), t, f.mgr)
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
		{"a custom id", "alice", entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "ticket", Ref: row("T-77"), Values: map[string]any{"title": "x"},
		}, func(err error) bool { return err != nil }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newChangesetFixture(t, tc.user, writemode.Live)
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
	assert.Len(t, got.Warnings, 1, "its relation goes with it")
	require.NotEmpty(t, got.BaseVersion)
	assert.LessOrEqual(t, len(got.BaseVersion), 128)

	e, err := f.st.GetEntity(context.Background(), row("T-1"))
	require.NoError(t, err)
	e.SetString("secret", "other")
	require.NoError(t, f.st.Store.UpdateEntity(context.Background(), e))
	assert.NotEqual(t, got.BaseVersion, f.mustPlan(t, deleteOp(row("T-1"))).BaseVersion, "any change counts")

	face := f.mustPlan(t, deleteOp(entity.Ref{ID: "P-1", Face: "draft"}))
	assert.Empty(t, face.Warnings)
	_, err = f.planAll(deleteOp(entity.Ref{ID: "P-1", Face: "published"}))
	requireForbidden(t, err)
	_, err = f.planAll(deleteOp(row("P-1")))
	requireForbidden(t, err)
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
