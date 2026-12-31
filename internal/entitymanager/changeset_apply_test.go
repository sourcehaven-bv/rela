package entitymanager_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

const applyMetaYAML = `
version: "1.0"
entities:
  ticket:
    label: Ticket
    id_prefix: "T-"
    id_type: sequential
    properties:
      title: {type: string, required: true}
      status: {type: string, values: [open, planned, done]}
      code: {type: string, unique: true}
      points: {type: integer}
      lane: {type: string}
      seen: {type: string}
      linked: {type: string}
      hidden: {type: string}
      phase: {type: phase}
      blockers:
        type: rows
        rows:
          max: 5
          fields:
            item: {type: string}
          refs:
            item: blocked-by
  project:
    label: Project
    id_prefix: "P-"
    id_type: manual
    properties:
      title: {type: string}
  step:
    label: Step
    id_prefix: "S-"
    id_type: sequential
    properties:
      title: {type: string}
      number: {type: string, sequence: {format: "ST-{number:3}"}}
  page:
    label: Page
    id_prefix: "G-"
    id_type: manual
    faces:
      draft: {label: Draft}
      published: {label: Published}
    properties:
      title: {type: string}
  heading:
    label: Heading
    id_prefix: "H-"
    id_type: manual
    properties:
      title: {type: string}
  vault:
    label: Vault
    id_prefix: "V-"
    id_type: manual
    properties:
      title: {type: string}
types:
  phase:
    values: [draft, ready]
    initial: draft
    transitions:
      - {from: draft, to: ready, when: "has_relation(entity, 'in_project')"}
relations:
  in_project: {from: [ticket], to: [project], max_outgoing: 1}
  see: {from: [ticket], to: [page]}
  area: {from: [ticket], to: [project], max_outgoing: 1}
  has_heading: {from: [project], to: [heading], owning: true}
  under_heading: {from: [ticket], to: [heading], within: area, on_change: clear}
  depends-on:
    from: [ticket]
    to: [ticket]
    properties:
      why: {type: string}
  blocked-by: {from: [ticket], to: [ticket]}
  has_step: {from: [ticket], to: [step], owning: true}
  stored-in: {from: [ticket], to: [vault]}
validations:
  - name: planned-needs-project
    description: A planned ticket has a project.
    entity_type: ticket
    enforce: write
    when: ["status=planned"]
    then_condition: "related(entity, 'in_project')"
`

const applyFlows = `
triggers:
  mark-seen:
    on: {entity: ticket, created: true}
    outputs:
      - set: {properties: {seen: "yes"}}
  mark-linked:
    on: {relation_created: in_project}
    outputs:
      - set: {properties: {linked: "yes"}}
  bad-lane:
    on: {entity: ticket, created: true, where: ["title=Odd"]}
    outputs:
      - set: {properties: {points: "abc"}}
  first-step:
    on: {entity: ticket, property: status, becomes: done}
    outputs:
      - create:
          type: step
          properties: {title: "Review {{new.title}}"}
          relate: {type: has_step, from: subject}
          if_exists: replace
`

const applyPolicy = `
roles:
  editor:
    read: ["ticket", "project", "step", "page", "heading"]
    create: ["ticket", "step", "page@draft"]
    update: ["ticket", "step", "page@draft"]
    delete: ["ticket", "step", "page@draft"]
  viewer:
    read: ["ticket", "project"]
assignments:
  alice: editor
  bob: viewer
`

// versionLog records versions with the proposer they were written for.
type versionLog struct {
	mu                  sync.Mutex
	entities, relations []string
	// linked holds the property of that name in each entity version.
	linked []any
	// onRecord, when set, runs at the first record.
	onRecord func()
}

func (l *versionLog) started() {
	if l.onRecord != nil {
		l.onRecord()
	}
}

func (l *versionLog) RecordVersion(ctx context.Context, v store.VersionInput) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.started()
	if err := ctx.Err(); err != nil {
		return err
	}
	p := audit.ProposalFrom(ctx)
	l.linked = append(l.linked, v.Properties["linked"])
	l.entities = append(l.entities, string(v.Op)+" "+v.EntityID+" "+p.Changeset)
	return nil
}

func (l *versionLog) RecordRelationVersion(ctx context.Context, v entitymanager.RelationVersionRecord) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.started()
	if err := ctx.Err(); err != nil {
		return err
	}
	p := audit.ProposalFrom(ctx)
	l.relations = append(l.relations, string(v.Op)+" "+v.Type+" "+p.Changeset)
	return nil
}

type applyFixture struct {
	st     store.Store
	mgr    *entitymanager.Manager
	cs     *entitymanager.Changesets
	aud    *audit.Memory
	fields *recordingGate
	guard  *fakeGuard
	hooks  *countingHooks
	log    *versionLog
	ctx    context.Context //nolint:containedctx // the fixture is one request
	// outcomes is what Record got; recordErr is what it returns.
	outcomes  *[]entitymanager.ApplyOutcome
	recordErr error
	clears    []entity.RelationKey
	panics    bool
}

// countingHooks is a before-save hook that changes nothing.
type countingHooks struct {
	calls atomic.Int32
	// onCall, when set, runs between the checks and the transaction.
	onCall func()
}

func (*countingHooks) Has(typ string) bool { return typ == "ticket" }

func (h *countingHooks) BeforeSave(
	context.Context, string, map[string]any, map[string]any,
) (entitymanager.SaveHookChange, error) {
	h.calls.Add(1)
	if h.onCall != nil {
		h.onCall()
	}
	return entitymanager.SaveHookChange{}, nil
}

// eachBackend runs fn on every store the build has.
func eachBackend(t *testing.T, fn func(t *testing.T, f *applyFixture)) {
	t.Helper()
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) { fn(t, newApplyFixture(t, b.open(t))) })
	}
}

func newApplyFixture(t *testing.T, st store.Store) *applyFixture {
	t.Helper()
	fields := &recordingGate{denied: map[string]bool{}, edgesDenied: map[string]bool{}}
	f := newApplyFixtureWith(t, st, fields)
	f.fields = fields
	return f
}

func newApplyFixtureWith(t *testing.T, st store.Store, fields entitymanager.FieldWriteGate) *applyFixture {
	t.Helper()
	meta, err := metamodel.Parse([]byte(applyMetaYAML))
	require.NoError(t, err)
	policy, err := acl.LoadPolicyBytes([]byte(applyPolicy))
	require.NoError(t, err)
	reads := store.ReadsView(st)
	d, err := acl.NewDeclarative(policy, aclstore.MustNewGraph(reads), reads,
		acl.WithPrincipalLookup(aclstore.MustNewPrincipalLookup(st)))
	require.NoError(t, err)
	rules, err := triggers.Parse([]byte(applyFlows), meta)
	require.NoError(t, err)
	engine, err := triggers.New(meta, rules)
	require.NoError(t, err)
	runner, err := autocascade.New(autocascade.Deps{Engine: engine})
	require.NoError(t, err)
	machines, err := transitions.CompileTransitions(meta)
	require.NoError(t, err)
	f := &applyFixture{
		st: st, aud: audit.NewMemory(),
		guard: &fakeGuard{}, hooks: &countingHooks{}, log: &versionLog{},
		outcomes: &[]entitymanager.ApplyOutcome{},
	}
	f.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: st, Meta: meta, Templater: laneTemplater{}, Audit: f.aud, ACL: d,
		Automation: entitymanager.AutomationDeps{Engine: engine, Cascade: runner}, Transitions: machines, TransitionChecks: entitymanager.TransitionChecks{Graph: edgeCounts{reads}},
		FieldGate: fields, AnchorGuard: f.guard, ReservedIDs: reservedIDs{}, TxHooks: entitymanager.TxHooks{Save: f.hooks},
		Observers: entitymanager.WriteObservers{Versions: f.log, RelationVersions: f.log},
		Copies:    entitymanager.CopyDeps{ReadGate: entitymanager.AllowAllCopyReadGate{}, Visibility: allowAllCopyVisibility(t, st)},
	})
	require.NoError(t, err)
	f.cs, err = entitymanager.NewChangesets(f.mgr)
	require.NoError(t, err)
	ctx := context.Background()
	for _, e := range []*entity.Entity{
		{ID: "T-1", Type: "ticket", Content: "old", Properties: map[string]any{
			"title": "One", "status": "open", "code": "A", "points": 3, "phase": "draft"}},
		{ID: "T-2", Type: "ticket", Properties: map[string]any{"title": "Two"}},
		{ID: "T-3", Type: "ticket", Properties: map[string]any{"title": "Three"}},
		{ID: "H-1", Type: "heading"},
		{ID: "S-1", Type: "step", Properties: map[string]any{"title": "Step"}},
		{ID: "P-1", Type: "project", Properties: map[string]any{"title": "Alpha"}},
		{ID: "P-2", Type: "project", Properties: map[string]any{"title": "Beta"}},
		{ID: "V-1", Type: "vault", Properties: map[string]any{"title": "Hidden"}},
		{ID: "G-1", Type: "page", Face: "draft", Properties: map[string]any{"title": "Draft"}},
		{ID: "G-1", Type: "page", Face: "published", Properties: map[string]any{"title": "Live"}},
	} {
		require.NoError(t, st.CreateEntity(ctx, e))
	}
	f.as(t, "alice", writemode.Propose)
	return f
}

// edgeCounts is the transition graph over st.
type edgeCounts struct{ st store.ViewReads }

func (g edgeCounts) OutgoingCounts(ctx context.Context, from entity.Ref) (map[string]int, error) {
	out := map[string]int{}
	for r, err := range g.st.ListRelations(ctx, store.RelationQuery{From: from.ID}) {
		if err != nil {
			return nil, err
		}
		out[r.Type]++
	}
	return out, nil
}

// as binds user to the fixture in a write mode.
func (f *applyFixture) as(t *testing.T, user string, mode writemode.Mode) {
	t.Helper()
	ctx := principal.With(context.Background(), principal.Principal{User: user, Tool: principal.ToolMCP})
	f.ctx = entitymanager.BindAs(writemode.With(ctx, mode), t, f.mgr)
}

func (f *applyFixture) seedEdge(t *testing.T, from, typ, to string) {
	t.Helper()
	_, err := f.st.CreateRelation(context.Background(), edge(from, typ, to), nil)
	require.NoError(t, err)
}

// newID in an op stands for the id that the first op, a create, gets.
const newID = "NEW"

// propose plans ops in order and returns them as a changeset, all selected.
// alice, who has proposal mode, proposes; the fixture then acts live.
func (f *applyFixture) propose(t *testing.T, ops ...entitymanager.ChangeOp) []entitymanager.ApplyOp {
	t.Helper()
	f.as(t, "alice", writemode.Propose)
	var earlier []entitymanager.ChangeOp
	var out []entitymanager.ApplyOp
	for i, op := range ops {
		if i > 0 && op.Ref.ID == newID {
			op.Ref.ID = out[0].Ref.ID
		}
		if i > 0 && op.Relation.From == newID {
			op.Relation.From = out[0].Ref.ID
		}
		if i > 0 && op.Relation.To == newID {
			op.Relation.To = out[0].Ref.ID
		}
		got, err := f.cs.Plan(f.ctx, earlier, op)
		require.NoError(t, err, "plan change %d", i+1)
		got.Op.Seq = i + 1
		earlier = append(earlier, got.Op)
		a := entitymanager.ApplyOp{
			ChangeOp: got.Op, State: entitymanager.ChangeSelected,
			Base: got.Base, BaseContent: got.BaseContent, BaseVersion: got.BaseVersion,
		}
		if got.Op.Kind == entitymanager.ChangeDelete {
			f.as(t, "alice", writemode.Live)
			seen, pErr := f.cs.PreviewDelete(f.ctx, got.Op.Ref)
			f.as(t, "alice", writemode.Propose)
			require.NoError(t, pErr)
			a.TakeAlong = seen.Digest
		}
		out = append(out, a)
	}
	f.as(t, "alice", writemode.Live)
	f.hooks.calls.Store(0)
	return out
}

func (f *applyFixture) apply(ops []entitymanager.ApplyOp) (*entitymanager.ApplyResult, error) {
	return f.cs.Apply(f.ctx, entitymanager.ApplyRequest{
		Proposer: audit.Proposal{Changeset: "CS-1", User: "robot", Tool: "mcp"}, Ops: ops, Clears: f.clears,
		Record: func(_ context.Context, _ store.Store, got []entitymanager.ApplyOutcome) error {
			*f.outcomes = got
			if f.panics {
				panic("record failed")
			}
			return f.recordErr
		},
	})
}

func (f *applyFixture) mustApply(t *testing.T, ops []entitymanager.ApplyOp) []string {
	t.Helper()
	res, err := f.apply(ops)
	require.NoError(t, err)
	out := make([]string, len(res.Outcomes))
	for i, o := range res.Outcomes {
		out[i] = o.Outcome
		assert.Empty(t, o.FollowUp, "follow-up of change %d", o.Seq)
	}
	assert.Len(t, *f.outcomes, len(out), "Record gets every outcome")
	return out
}

func (f *applyFixture) get(t *testing.T, ref entity.Ref) *entity.Entity {
	t.Helper()
	e, err := f.st.GetEntity(context.Background(), ref)
	require.NoError(t, err)
	return e
}

func (f *applyFixture) gone(id string) bool {
	_, err := f.st.GetEntity(context.Background(), row(id))
	return errors.Is(err, store.ErrNotFound)
}

func (f *applyFixture) hasEdge(from, typ, to string) bool {
	_, err := f.st.GetRelation(context.Background(), edge(from, typ, to))
	return err == nil
}

// refusedOps returns the seqs an apply refused.
func refusedOps(t *testing.T, err error) []int {
	t.Helper()
	failed, ok := errors.AsType[*entitymanager.ApplyError](err)
	require.True(t, ok, "want an ApplyError, got %v", err)
	var out []int
	for _, op := range failed.Ops {
		out = append(out, op.Seq)
	}
	return out
}

func requireConflict(t *testing.T, err error, property string) {
	t.Helper()
	conflict, ok := errors.AsType[*entitymanager.ChangeConflictError](err)
	require.True(t, ok, "want a conflict, got %v", err)
	assert.Equal(t, property, conflict.Property)
}

func (f *applyFixture) auditOps(op string) []audit.Record {
	var out []audit.Record
	for _, r := range f.aud.Records() {
		if r.Op == op {
			out = append(out, r)
		}
	}
	return out
}

func set(kv ...any) map[string]any {
	out := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func TestApply_WritesEveryKind(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.seedEdge(t, "T-1", "depends-on", "T-2")
		body := "new"
		patch := patchOp("T-1", set("title", "Uno", "code", "B"))
		patch.Content = &body
		ops := f.propose(t, createTicket("Fresh"), patch, unrelateOp("T-1", "depends-on", "T-2"),
			relateOp("T-1", "in_project", "P-1"), deleteOp(row("T-3")))
		ops[1].EditedBy = "alice"
		assert.Equal(t, []string{"applied", "applied", "applied", "applied", "applied"}, f.mustApply(t, ops))

		created := f.get(t, ops[0].Ref)
		assert.Equal(t, "Fresh", created.Properties["title"])
		assert.Equal(t, "inbox", created.Properties["lane"], "the template applies")
		assert.Equal(t, "yes", created.Properties["seen"], "the on-create automation ran")
		one := f.get(t, row("T-1"))
		assert.Equal(t, "Uno", one.Properties["title"])
		assert.Equal(t, "new", one.Content)
		assert.Equal(t, "yes", one.Properties["linked"], "the relation trigger ran")
		assert.False(t, f.hasEdge("T-1", "depends-on", "T-2"))
		assert.True(t, f.hasEdge("T-1", "in_project", "P-1"))

		records := f.aud.Records()
		require.NotEmpty(t, records)
		for _, r := range records {
			assert.Equal(t, "alice", r.Principal.User, "%s is the reviewer's write", r.Op)
			require.NotNil(t, r.ProposedBy, "%s names its proposer", r.Op)
			assert.Equal(t, "robot", r.ProposedBy.User)
		}
		updates := f.auditOps(audit.OpUpdateEntity)
		assert.True(t, slices.ContainsFunc(updates, func(r audit.Record) bool { return r.ProposedBy.EditedBy == "alice" }))
		assert.Contains(t, f.log.entities, "create "+ops[0].Ref.ID+" CS-1")
		assert.Contains(t, f.log.entities, "update T-1 CS-1")
		assert.Contains(t, f.log.relations, "create in_project CS-1")
		assert.Contains(t, f.log.relations, "delete depends-on CS-1")
	})
}

func TestApply_RefusesProposalMode(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	ops := f.propose(t, patchOp("T-1", set("title", "Uno")))
	f.as(t, "alice", writemode.Propose)
	_, err := f.apply(ops)
	requireForbidden(t, err)
	assert.Len(t, f.auditOps(audit.OpDeniedWrite), 1)
	assert.Equal(t, "One", f.get(t, row("T-1")).Properties["title"])
}

func TestApply_RefusesIncompleteRequest(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	ops := f.propose(t, patchOp("T-1", set("title", "Uno")), relateOp("T-1", "in_project", "P-1"))
	record := func(context.Context, store.Store, []entitymanager.ApplyOutcome) error { return nil }
	by := audit.Proposal{Changeset: "CS-1", User: "robot"}
	unplanned := ops[0]
	unplanned.Type = ""
	again := ops[1]
	again.Seq = 3
	left := slices.Clone(ops)
	left[0].State, left[1].State = entitymanager.ChangeOther, entitymanager.ChangeAccepted
	var many []entitymanager.ApplyOp
	for i := range entitymanager.MaxBatchOperations + 1 {
		op := ops[0]
		op.Seq = i
		many = append(many, op)
	}
	for name, req := range map[string]entitymanager.ApplyRequest{
		"no changeset":          {Proposer: audit.Proposal{User: "robot"}, Ops: ops, Record: record},
		"no proposer":           {Proposer: audit.Proposal{Changeset: "CS-1"}, Ops: ops, Record: record},
		"no record":             {Proposer: by, Ops: ops},
		"nothing selected":      {Proposer: by, Ops: left, Record: record},
		"one change twice":      {Proposer: by, Ops: append(slices.Clone(ops), ops[0]), Record: record},
		"two on one relation":   {Proposer: by, Ops: append(slices.Clone(ops), again), Record: record},
		"a change not planned":  {Proposer: by, Ops: []entitymanager.ApplyOp{unplanned}, Record: record},
		"more than one request": {Proposer: by, Ops: many, Record: record},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := f.cs.Apply(f.ctx, req)
			require.Error(t, err)
			_, refused := errors.AsType[*entitymanager.ApplyError](err)
			assert.False(t, refused, "a bug of the caller is no refusal of a change")
		})
	}
	assert.Equal(t, "One", f.get(t, row("T-1")).Properties["title"])
}

// TestApply_RelationContent: the body and the values of a proposed relation
// are stored with it.
func TestApply_RelationContent(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		op := withText(relateOp("T-1", "blocked-by", "T-2"), "because")
		withValues := withText(relateOp("T-1", "depends-on", "T-2"), "needs it")
		withValues.Values = map[string]any{"why": "x"}
		f.mustApply(t, f.propose(t, op, withValues))
		for key, want := range map[entity.RelationKey]string{op.Relation: "because", withValues.Relation: "needs it"} {
			got, err := f.st.GetRelation(context.Background(), key)
			require.NoError(t, err)
			assert.Equal(t, want, got.Content, key.Type)
		}
		got, err := f.st.GetRelation(context.Background(), withValues.Relation)
		require.NoError(t, err)
		assert.Equal(t, "x", got.Properties["why"])
	})
}

// TestApply_Chain pins that a change which was left out or edited does not
// come back through a later one that builds on it.
func withText(op entitymanager.ChangeOp, text string) entitymanager.ChangeOp {
	op.Content = &text
	return op
}

func TestApply_Chain(t *testing.T) {
	body := func(id, text string) entitymanager.ChangeOp {
		op := patchOp(id, nil)
		op.Content = &text
		return op
	}
	other := func(i int) func([]entitymanager.ApplyOp) {
		return func(ops []entitymanager.ApplyOp) { ops[i].State = entitymanager.ChangeOther }
	}
	for _, tc := range []struct {
		name    string
		ops     []entitymanager.ChangeOp
		edit    func(ops []entitymanager.ApplyOp)
		before  func(t *testing.T, f *applyFixture)
		refused []int
		title   string
	}{
		{name: "all selected", title: "c", ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c"))}},
		{name: "first left out", refused: []int{2}, edit: other(0), ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c"))}},
		{name: "middle left out", refused: []int{3}, edit: other(1), ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c")), patchOp("T-1", set("title", "d"))}},
		{name: "first edited", refused: []int{2}, ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c"))},
			edit: func(ops []entitymanager.ApplyOp) { ops[0].Values = set("title", "x") }},
		{name: "another property left out", title: "c", edit: other(0), ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("code", "Z")), patchOp("T-1", set("title", "c"))}},
		{name: "body left out", refused: []int{2}, edit: other(0), ops: []entitymanager.ChangeOp{
			body("T-1", "b"), body("T-1", "c")}},
		{name: "patch of a create, patch before it left out", refused: []int{3}, edit: other(1),
			ops: []entitymanager.ChangeOp{createTicket("a"), patchOp(newID, set("title", "b")),
				patchOp(newID, set("title", "c"))}},
		{name: "value taken out of a create", refused: []int{2}, ops: []entitymanager.ChangeOp{
			createTicket("a"), patchOp(newID, set("code", "Z"))},
			edit: func(ops []entitymanager.ApplyOp) {
				ops[1].Base = set("code", "Y")
			}},
		{name: "text taken out of a create", refused: []int{2}, ops: []entitymanager.ChangeOp{
			withText(createTicket("a"), "b"), body(newID, "c")},
			edit: func(ops []entitymanager.ApplyOp) { ops[0].Content = nil }},
		{name: "create left out", refused: []int{2}, edit: other(0), ops: []entitymanager.ChangeOp{
			createTicket("a"), patchOp(newID, set("title", "b"))}},
		{name: "relation to a create left out", refused: []int{2}, edit: other(0), ops: []entitymanager.ChangeOp{
			createTicket("a"), relateOp("T-1", "depends-on", newID)}},
		{name: "live value in the middle of the chain", title: "c", ops: []entitymanager.ChangeOp{
			patchOp("T-1", set("title", "b")), patchOp("T-1", set("title", "c"))},
			before: func(t *testing.T, f *applyFixture) {
				t.Helper()
				_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set("title", "b")})
				require.NoError(t, err)
			}},
		{name: "live value changed", refused: []int{1}, ops: []entitymanager.ChangeOp{patchOp("T-1", set("title", "b"))},
			before: func(t *testing.T, f *applyFixture) {
				t.Helper()
				_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set("title", "z")})
				require.NoError(t, err)
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newApplyFixture(t, concBackends[0].open(t))
			ops := f.propose(t, tc.ops...)
			if tc.edit != nil {
				tc.edit(ops)
			}
			if tc.before != nil {
				tc.before(t, f)
			}
			_, err := f.apply(ops)
			if tc.refused != nil {
				assert.Equal(t, tc.refused, refusedOps(t, err))
				_, conflict := errors.AsType[*entitymanager.ChangeConflictError](err)
				assert.True(t, conflict)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.title, f.get(t, row("T-1")).Properties["title"])
		})
	}
}

func TestApply_PatchOfAcceptedCreate(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, createTicket("a"), patchOp(newID, set("title", "b", "lane", "fast")))
		ops[1].State = entitymanager.ChangeOther
		assert.Equal(t, []string{"applied"}, f.mustApply(t, ops))
		ops[0].State, ops[1].State = entitymanager.ChangeAccepted, entitymanager.ChangeSelected
		assert.Equal(t, []string{"applied"}, f.mustApply(t, ops))
		got := f.get(t, ops[0].Ref)
		assert.Equal(t, "b", got.Properties["title"])
		assert.Equal(t, "fast", got.Properties["lane"])
	})
}

func TestApply_Already(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.seedEdge(t, "T-1", "depends-on", "T-2")
		ops := f.propose(t, patchOp("T-1", set("title", "Uno")), unrelateOp("T-1", "depends-on", "T-2"),
			relateOp("T-1", "in_project", "P-1"))
		_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set("title", "Uno")})
		require.NoError(t, err)
		require.NoError(t, f.st.DeleteRelation(context.Background(), edge("T-1", "depends-on", "T-2")))
		f.seedEdge(t, "T-1", "in_project", "P-1")
		before := len(f.aud.Records())
		assert.Equal(t, []string{"already", "already", "already"}, f.mustApply(t, ops))
		assert.Len(t, f.aud.Records(), before, "nothing was written")
	})
}

// TestApply_Joint pins the checks that count several accepted changes.
func TestApply_Joint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		edges   [][3]string
		ops     []entitymanager.ChangeOp
		edit    func([]entitymanager.ApplyOp)
		refused bool
		check   func(t *testing.T, f *applyFixture)
	}{
		{name: "move a bounded relation", edges: [][3]string{{"T-1", "in_project", "P-1"}},
			ops: []entitymanager.ChangeOp{unrelateOp("T-1", "in_project", "P-1"), relateOp("T-1", "in_project", "P-2")},
			check: func(t *testing.T, f *applyFixture) {
				t.Helper()
				assert.True(t, f.hasEdge("T-1", "in_project", "P-2"))
				assert.False(t, f.hasEdge("T-1", "in_project", "P-1"))
			}},
		{name: "a rule met by a relation in the selection",
			ops: []entitymanager.ChangeOp{relateOp("T-1", "in_project", "P-1"), patchOp("T-1", set("status", "planned"))},
			check: func(t *testing.T, f *applyFixture) {
				t.Helper()
				assert.Equal(t, "planned", f.get(t, row("T-1")).Properties["status"])
			}},
		{name: "a transition that needs a relation in the selection",
			ops: []entitymanager.ChangeOp{relateOp("T-1", "in_project", "P-1"), patchOp("T-1", set("phase", "ready"))},
			check: func(t *testing.T, f *applyFixture) {
				t.Helper()
				assert.Equal(t, "ready", f.get(t, row("T-1")).Properties["phase"])
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachBackend(t, func(t *testing.T, f *applyFixture) {
				t.Helper()
				for _, e := range tc.edges {
					f.seedEdge(t, e[0], e[1], e[2])
				}
				f.mustApply(t, f.proposeLoose(t, tc.ops...))
				tc.check(t, f)
			})
		})
	}
}

// proposeLoose builds the changeset without Plan, for selections whose ops
// only fit together.
func (f *applyFixture) proposeLoose(t *testing.T, ops ...entitymanager.ChangeOp) []entitymanager.ApplyOp {
	t.Helper()
	out := make([]entitymanager.ApplyOp, len(ops))
	for i, op := range ops {
		op.Seq = i + 1
		a := entitymanager.ApplyOp{ChangeOp: op, State: entitymanager.ChangeSelected}
		if op.Kind == entitymanager.ChangePatch {
			stored := f.get(t, op.Ref)
			a.Type, a.Base = stored.Type, map[string]any{}
			for name := range op.Values {
				if v, ok := stored.Properties[name]; ok {
					a.Base[name] = v
				}
			}
		}
		out[i] = a
	}
	f.as(t, "alice", writemode.Live)
	return out
}

func TestApply_JointRefusals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		edges [][3]string
		seqs  []int
		want  string
		ops   []entitymanager.ChangeOp
	}{
		{"two projects", nil, []int{2}, "in_project", []entitymanager.ChangeOp{
			relateOp("T-1", "in_project", "P-1"), relateOp("T-1", "in_project", "P-2")}},
		{"a rule broken by removing the relation", [][3]string{{"T-1", "in_project", "P-1"}}, []int{1}, "planned-needs-project", []entitymanager.ChangeOp{
			patchOp("T-1", set("status", "planned")), unrelateOp("T-1", "in_project", "P-1")}},
		{"a rule of a row that only loses the relation", [][3]string{{"T-4", "in_project", "P-1"}}, []int{1},
			"planned-needs-project", []entitymanager.ChangeOp{unrelateOp("T-4", "in_project", "P-1")}},
		{"a transition whose relation goes", [][3]string{{"T-1", "in_project", "P-1"}}, []int{1}, "phase", []entitymanager.ChangeOp{
			patchOp("T-1", set("phase", "ready")), unrelateOp("T-1", "in_project", "P-1")}},
		{"two owners", nil, []int{2}, "has_step", []entitymanager.ChangeOp{
			relateOp("T-1", "has_step", "S-1"), relateOp("T-2", "has_step", "S-1")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachBackend(t, func(t *testing.T, f *applyFixture) {
				t.Helper()
				for _, e := range tc.edges {
					f.seedEdge(t, e[0], e[1], e[2])
				}
				require.NoError(t, f.st.CreateEntity(context.Background(), &entity.Entity{
					ID: "T-4", Type: "ticket", Properties: map[string]any{"title": "Four", "status": "planned"}}))
				_, err := f.apply(f.proposeLoose(t, tc.ops...))
				assert.Equal(t, tc.seqs, refusedOps(t, err))
				require.ErrorContains(t, err, tc.want)
				if !store.TxRollsBack(f.st) {
					return
				}
				one := f.get(t, row("T-1"))
				assert.Equal(t, "open", one.Properties["status"])
				assert.Equal(t, "draft", one.Properties["phase"])
				assert.Equal(t, len(tc.edges) > 0 && tc.edges[0][0] == "T-1", f.hasEdge("T-1", "in_project", "P-1"))
				assert.False(t, f.hasEdge("T-1", "has_step", "S-1"))
			})
		})
	}
}

func TestApply_Deletes(t *testing.T) {
	t.Run("an owner and what it owns", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			f.seedEdge(t, "T-1", "has_step", "S-1")
			ops := f.propose(t, deleteOp(row("S-1")), deleteOp(row("T-1")))
			assert.Equal(t, []string{"applied", "applied"}, f.mustApply(t, ops))
			assert.True(t, f.gone("S-1"))
			assert.True(t, f.gone("T-1"))
		})
	})
	t.Run("a relation that both take along", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			f.seedEdge(t, "T-1", "depends-on", "T-2")
			assert.Equal(t, []string{"applied", "applied"},
				f.mustApply(t, f.propose(t, deleteOp(row("T-1")), deleteOp(row("T-2")))))
			assert.True(t, f.gone("T-1"))
			assert.True(t, f.gone("T-2"))
		})
	})
	t.Run("one face", func(t *testing.T) {
		eachBackend(t, func(t *testing.T, f *applyFixture) {
			t.Helper()
			ref := entity.Ref{ID: "G-1", Face: "draft"}
			f.mustApply(t, f.propose(t, deleteOp(ref)))
			_, err := f.st.GetEntity(context.Background(), ref)
			require.ErrorIs(t, err, store.ErrNotFound)
			f.get(t, entity.Ref{ID: "G-1", Face: "published"})
		})
	})
	t.Run("a readable relation came in", func(t *testing.T) {
		f := newApplyFixture(t, concBackends[0].open(t))
		ops := f.propose(t, deleteOp(row("T-1")))
		f.seedEdge(t, "T-2", "depends-on", "T-1")
		_, err := f.apply(ops)
		requireConflict(t, err, "")
		assert.False(t, f.gone("T-1"))
	})
	t.Run("a hidden relation came in", func(t *testing.T) {
		f := newApplyFixture(t, concBackends[0].open(t))
		ops := f.propose(t, deleteOp(row("T-1")))
		f.seedEdge(t, "T-1", "stored-in", "V-1")
		f.mustApply(t, ops)
		assert.True(t, f.gone("T-1"))
	})
	t.Run("the row changed", func(t *testing.T) {
		f := newApplyFixture(t, concBackends[0].open(t))
		ops := f.propose(t, deleteOp(row("T-1")))
		_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set("title", "z")})
		require.NoError(t, err)
		_, err = f.apply(ops)
		requireConflict(t, err, "")
	})
	t.Run("another change needs the entity", func(t *testing.T) {
		f := newApplyFixture(t, concBackends[0].open(t))
		for name, op := range map[string]entitymanager.ChangeOp{
			"relate": relateOp("T-2", "depends-on", "T-1"), "reference": patchOp("T-2", set("blockers", []any{map[string]any{"item": "T-1"}})),
		} {
			needs := f.proposeLoose(t, op)[0]
			needs.Seq = 2
			_, err := f.apply(append(f.propose(t, deleteOp(row("T-1"))), needs))
			assert.Equal(t, []int{2}, refusedOps(t, err), name)
			assert.NotContains(t, err.Error(), "T-1", name)
		}
	})
}

func TestPreviewDelete(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	f.seedEdge(t, "T-1", "has_step", "S-1")
	f.seedEdge(t, "T-1", "stored-in", "V-1")
	f.as(t, "alice", writemode.Live)
	got, err := f.cs.PreviewDelete(f.ctx, row("T-1"))
	require.NoError(t, err)
	assert.Equal(t, []entitymanager.OwnedEntity{{ID: "S-1", Type: "step"}}, got.Owned)
	assert.Equal(t, []entity.RelationKey{edge("T-1", "has_step", "S-1")}, got.Relations)
	require.Len(t, got.Warnings, 1)

	_, hidden := f.cs.PreviewDelete(f.ctx, row("V-1"))
	_, missing := f.cs.PreviewDelete(f.ctx, row("V-9"))
	require.Error(t, hidden)
	require.Error(t, missing)
	assert.Equal(t, redactID(hidden.Error()), redactID(missing.Error()))

	f.as(t, "bob", writemode.Live)
	_, err = f.cs.PreviewDelete(f.ctx, row("T-1"))
	requireForbidden(t, err)
	assert.Empty(t, f.aud.Records(), "a preview attempts nothing")
}

// TestApply_Gates pins that a refusal runs no hook and writes nothing, and that
// a refusal of the access rules leaves one denied-write record per op.
func TestApply_Gates(t *testing.T) {
	body := "new"
	withBody := patchOp("T-1", nil)
	withBody.Content = &body
	withWhy := relateOp("T-1", "depends-on", "T-3")
	withWhy.Values = set("why", "because")
	for _, tc := range []struct {
		name string
		op   entitymanager.ChangeOp
		deny func(f *applyFixture)
	}{
		{"property", patchOp("T-1", set("title", "b")), func(f *applyFixture) { f.fields.denied["title"] = true }},
		{"property of a create", createTicket("b"), func(f *applyFixture) { f.fields.denied["title"] = true }},
		{"body", withBody, func(f *applyFixture) { f.fields.contentDenied = true }},
		{"relation to add", relateOp("T-1", "depends-on", "T-3"), func(f *applyFixture) {
			f.fields.edgesDenied["create:depends-on"] = true
		}},
		{"relation to remove", unrelateOp("T-1", "blocked-by", "T-3"), func(f *applyFixture) {
			f.fields.edgesDenied["remove:blocked-by"] = true
		}},
		{"relation property", withWhy, func(f *applyFixture) { f.fields.denied["why"] = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newApplyFixture(t, concBackends[0].open(t))
			f.seedEdge(t, "T-1", "blocked-by", "T-3")
			ops := f.propose(t, patchOp("T-2", set("title", "fine")), tc.op)
			tc.deny(f)
			if tc.name == "property" {
				ops[0].State = entitymanager.ChangeOther
			}
			if tc.name == "property of a create" {
				ops[0].State = entitymanager.ChangeOther
			}
			_, err := f.apply(ops)
			assert.Equal(t, []int{2}, refusedOps(t, err))
			assert.Zero(t, f.hooks.calls.Load(), "no hook runs for a refused selection")
			assert.Equal(t, "Two", f.get(t, row("T-2")).Properties["title"])
		})
	}
	t.Run("a reader", func(t *testing.T) {
		f := newApplyFixture(t, concBackends[0].open(t))
		ops := f.propose(t, patchOp("T-1", set("title", "b")), createTicket("c"),
			relateOp("T-1", "in_project", "P-1"), deleteOp(row("T-3")))
		f.as(t, "bob", writemode.Live)
		_, err := f.apply(ops)
		assert.Equal(t, []int{1, 2, 3, 4}, refusedOps(t, err), "every change gets its own refusal")
		requireForbidden(t, err)
		assert.Len(t, f.auditOps(audit.OpDeniedWrite), 4)
	})
	t.Run("a hidden end equals a missing one", func(t *testing.T) {
		f := newApplyFixture(t, concBackends[0].open(t))
		_, hidden := f.apply(f.proposeLoose(t, relateOp("T-1", "stored-in", "V-1")))
		_, missing := f.apply(f.proposeLoose(t, relateOp("T-1", "stored-in", "V-9")))
		require.Error(t, hidden)
		require.Error(t, missing)
		assert.Equal(t, redactID(hidden.Error()), redactID(missing.Error()))
	})
}

// laneRule refuses adding or removing depends-on from a ticket whose lane is
// not "fast", as a `relations:` rule with a condition on the source does.
type laneRule struct{ *recordingGate }

func (g laneRule) CheckRelationOp(ctx context.Context, source acl.EdgeSource, relType string, op acl.Op) error {
	if relType != "depends-on" || source.Row.Properties["lane"] == "fast" {
		return g.recordingGate.CheckRelationOp(ctx, source, relType, op)
	}
	rule := affordances.RuleRelationNotCreatable
	if op == acl.OpDelete {
		rule = affordances.RuleRelationNotRemovable
	}
	return &affordances.FieldWriteError{Rule: rule, Path: relType, Reason: "the lane is not fast"}
}

func newLaneRuleFixture(t *testing.T) *applyFixture {
	t.Helper()
	fields := &recordingGate{denied: map[string]bool{}, edgesDenied: map[string]bool{}}
	f := newApplyFixtureWith(t, concBackends[0].open(t), laneRule{fields})
	f.fields = fields
	return f
}

// setLane writes the lane of T-1 straight to the store, as another writer
// between the plan and the apply.
func (f *applyFixture) setLane(t *testing.T, lane string) {
	t.Helper()
	e := f.get(t, row("T-1"))
	e.Properties["lane"] = lane
	require.NoError(t, f.st.UpdateEntity(context.Background(), e))
}

// TestApply_EdgeRulesSeeTheSelection pins that the apply judges an edge on
// its source as the selection writes it: a patch or a create in the same
// changeset can be what allows the edge, or what refuses it.
func TestApply_EdgeRulesSeeTheSelection(t *testing.T) {
	t.Run("an earlier patch of the source", func(t *testing.T) {
		f := newLaneRuleFixture(t)
		ops := f.propose(t, patchOp("T-1", set("lane", "fast")), relateOp("T-1", "depends-on", "T-3"))
		assert.Equal(t, []string{"applied", "applied"}, f.mustApply(t, ops))
		assert.True(t, f.hasEdge("T-1", "depends-on", "T-3"))
	})
	t.Run("a create of the source", func(t *testing.T) {
		f := newLaneRuleFixture(t)
		create := createTicket("Fast")
		create.Values["lane"] = "fast"
		ops := f.propose(t, create, relateOp(newID, "depends-on", "T-3"))
		assert.Equal(t, []string{"applied", "applied"}, f.mustApply(t, ops))
		assert.True(t, f.hasEdge(ops[0].Ref.ID, "depends-on", "T-3"))
	})
	t.Run("a later patch of the source", func(t *testing.T) {
		f := newLaneRuleFixture(t)
		f.setLane(t, "fast")
		ops := f.propose(t, relateOp("T-1", "depends-on", "T-3"), patchOp("T-1", set("lane", "slow")))
		before := len(f.auditOps(audit.OpDeniedWrite))
		_, err := f.apply(ops)
		assert.Equal(t, []int{1}, refusedOps(t, err))
		assert.Len(t, f.auditOps(audit.OpDeniedWrite), before+1)
		assert.False(t, f.hasEdge("T-1", "depends-on", "T-3"))
		assert.Equal(t, "fast", f.get(t, row("T-1")).Properties["lane"], "the patch is not written")
	})
}

// TestApply_EdgeRuleChangedSincePlan pins that the apply asks the relation
// rules again: the plan allowed the edge, and the source changed before the
// apply. The refusal is the field gate's, with one denied-write record.
func TestApply_EdgeRuleChangedSincePlan(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored bool
		op     entitymanager.ChangeOp
	}{
		{"add", false, relateOp("T-1", "depends-on", "T-3")},
		{"remove", true, unrelateOp("T-1", "depends-on", "T-3")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLaneRuleFixture(t)
			f.setLane(t, "fast")
			if tc.stored {
				f.seedEdge(t, "T-1", "depends-on", "T-3")
			}
			ops := f.propose(t, patchOp("T-2", set("title", "fine")), tc.op)
			f.setLane(t, "slow")
			before := len(f.auditOps(audit.OpDeniedWrite))
			_, err := f.apply(ops)
			assert.Equal(t, []int{2}, refusedOps(t, err))
			refusal, ok := errors.AsType[*affordances.FieldWriteError](err)
			require.True(t, ok, "want a field write refusal, got %v", err)
			assert.True(t, refusal.RefusesEdge())
			assert.Len(t, f.auditOps(audit.OpDeniedWrite), before+1)
			assert.Equal(t, tc.stored, f.hasEdge("T-1", "depends-on", "T-3"))
			assert.Equal(t, "Two", f.get(t, row("T-2")).Properties["title"])
		})
	}
}

// TestApply_EdgeSourceChangedBeforeTheTransaction pins that the transaction
// compares the stored source rows that the relation rules judged: a change
// after the judge makes the apply judge again, which refuses.
func TestApply_EdgeSourceChangedBeforeTheTransaction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		stored bool
		op     entitymanager.ChangeOp
	}{
		{"add", false, relateOp("T-1", "depends-on", "T-3")},
		{"remove", true, unrelateOp("T-1", "depends-on", "T-3")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLaneRuleFixture(t)
			f.setLane(t, "fast")
			if tc.stored {
				f.seedEdge(t, "T-1", "depends-on", "T-3")
			}
			ops := f.propose(t, patchOp("T-2", set("title", "fine")), tc.op)
			var once sync.Once
			f.hooks.onCall = func() { once.Do(func() { f.setLane(t, "slow") }) }
			before := len(f.auditOps(audit.OpDeniedWrite))
			_, err := f.apply(ops)
			assert.Equal(t, []int{2}, refusedOps(t, err))
			refusal, ok := errors.AsType[*affordances.FieldWriteError](err)
			require.True(t, ok, "want a field write refusal, got %v", err)
			assert.True(t, refusal.RefusesEdge())
			assert.Len(t, f.auditOps(audit.OpDeniedWrite), before+1)
			assert.Equal(t, tc.stored, f.hasEdge("T-1", "depends-on", "T-3"))
			assert.Equal(t, "Two", f.get(t, row("T-2")).Properties["title"])
		})
	}
}

// TestApply_Rollback pins that a failure in the transaction leaves nothing
// where the store can roll back, and is reported where it cannot.
func TestApply_Rollback(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("title", "Uno")), createTicket("Fresh"), deleteOp(row("T-3")),
			deleteOp(entity.Ref{ID: "G-1", Face: "draft"}))
		f.recordErr = errors.New("the claim is gone")
		_, err := f.apply(ops)
		require.ErrorIs(t, err, f.recordErr)
		failed, ok := errors.AsType[*entitymanager.ApplyError](err)
		require.True(t, ok)
		if !store.TxRollsBack(f.st) {
			assert.ElementsMatch(t, []int{1, 2, 3, 4}, failed.Written)
			return
		}
		assert.Empty(t, failed.Written)
		assert.Equal(t, "One", f.get(t, row("T-1")).Properties["title"])
		assert.True(t, f.gone(ops[1].Ref.ID))
		assert.False(t, f.gone("T-3"))
		assert.Contains(t, f.guard.undoneRefs(), "G-1@draft", "the channel is put back")
		assert.Empty(t, f.log.entities)
		for _, r := range f.aud.Records() {
			assert.Equal(t, audit.OpDeniedWrite, r.Op, "no write is on record")
		}
	})
}

func TestApply_CancelledAfterCommit(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("status", "done")), deleteOp(row("T-3")))
		ctx, cancel := context.WithCancel(f.ctx)
		f.ctx, f.log.onRecord = ctx, cancel
		f.mustApply(t, ops)
		assert.Contains(t, f.log.entities, "update T-1 CS-1")
	})
}

func TestApply_CascadeNamesTheProposer(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.mustApply(t, f.propose(t, patchOp("T-1", set("status", "done"))))
		made := f.auditOps(audit.OpCreateEntity)
		require.Len(t, made, 1, "the automation made its step")
		require.NotNil(t, made[0].ProposedBy)
		assert.Equal(t, "CS-1", made[0].ProposedBy.Changeset)
	})
}

// TestApply_ConcurrentSelections races the same selection twice and an apply
// against a direct change.
func TestApply_ConcurrentSelections(t *testing.T) {
	for _, b := range concBackends {
		t.Run(b.name, func(t *testing.T) {
			f := newApplyFixtureWith(t, b.open(t), entitymanager.AllowAllFieldGate{})
			ops := f.propose(t, createTicket("Fresh"), patchOp("T-1", set("title", "Uno")))
			var done atomic.Int32
			race(4, func(i int) error {
				if i == 0 {
					_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set("code", "live")})
					assert.NoError(t, err)
					return err
				}
				_, err := f.cs.Apply(f.ctx, entitymanager.ApplyRequest{
					Proposer: audit.Proposal{Changeset: "CS-1", User: "robot"}, Ops: ops,
					Record: func(ctx context.Context, view store.Store, _ []entitymanager.ApplyOutcome) error {
						return view.CreateEntity(ctx, &entity.Entity{ID: "P-claim", Type: "project"})
					},
				})
				if err == nil {
					done.Add(1)
				}
				return err
			})
			got := f.get(t, row("T-1"))
			assert.Equal(t, "live", got.Properties["code"], "the direct change stays")
			if store.TxRollsBack(f.st) {
				assert.Equal(t, int32(1), done.Load(), "one selection lands")
				assert.Equal(t, "Uno", got.Properties["title"])
			}
			assert.LessOrEqual(t, done.Load(), int32(1))
		})
	}
}

func TestApply_WriteRecheckInTransaction(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-1", set("title", "Uno")))
		f.fields.recheck = true
		f.fields.onCheck = func(context.Context) { f.fields.denied["title"] = true }
		_, err := f.apply(ops)
		assert.Equal(t, []int{1}, refusedOps(t, err))
		assert.Equal(t, "One", f.get(t, row("T-1")).Properties["title"])
	})
}

func TestApply_LargestSelection(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		var ops []entitymanager.ChangeOp
		for i := range entitymanager.MaxBatchOperations / 2 {
			ops = append(ops, createTicket("Many"), patchOp("T-1", set("title", fmt.Sprint("Title ", i))))
		}
		planned := f.propose(t, ops...)
		start := time.Now()
		assert.Len(t, f.mustApply(t, planned), entitymanager.MaxBatchOperations)
		assert.Less(t, time.Since(start), 20*time.Second)
	})
}

// TestApply_RetriesOnce pins that a change between the checks and the
// transaction is judged again, once.
func TestApply_RetriesOnce(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		touch := func(name, value string) func() {
			return func() {
				_, err := f.mgr.PatchEntity(f.ctx, "T-1", entity.Patch{Properties: set(name, value)})
				assert.NoError(t, err)
			}
		}
		once := func(fn func()) func() {
			return func() { f.hooks.onCall = nil; fn() }
		}
		ops := f.propose(t, patchOp("T-1", set("title", "Uno")))
		f.hooks.onCall = once(touch("code", "elsewhere"))
		f.mustApply(t, ops)
		got := f.get(t, row("T-1"))
		assert.Equal(t, "Uno", got.Properties["title"])
		assert.Equal(t, "elsewhere", got.Properties["code"], "the other change stays")

		ops = f.propose(t, patchOp("T-1", set("title", "Due")))
		f.hooks.onCall = once(touch("title", "theirs"))
		_, err := f.apply(ops)
		assert.Equal(t, []int{1}, refusedOps(t, err))
		requireConflict(t, err, "title")
		assert.Equal(t, "theirs", f.get(t, row("T-1")).Properties["title"])
	})
}

// TestApply_CreatedSource pins that the automations of a create and of its
// relations both land, and that references in rows become relations.
func TestApply_CreatedSource(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		relate := relateOp(newID, "in_project", "P-1")
		blocked := createTicket("Blocked")
		blocked.Values["blockers"] = []any{map[string]any{"item": "T-2"}}
		ops := f.propose(t, blocked, relate, patchOp(newID, set("status", "planned")))
		f.mustApply(t, ops)
		got := f.get(t, ops[0].Ref)
		assert.Equal(t, "yes", got.Properties["seen"])
		assert.Equal(t, "yes", got.Properties["linked"])
		assert.Equal(t, "planned", got.Properties["status"])
		assert.True(t, f.hasEdge(got.ID, "in_project", "P-1"))
		assert.True(t, f.hasEdge(got.ID, "blocked-by", "T-2"))
	})
}

// TestApply_UniqueValue pins that a unique value is checked over the
// selection and what is stored.
func TestApply_UniqueValue(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		ops := f.propose(t, patchOp("T-2", set("code", "Z")))
		_, err := f.mgr.PatchEntity(f.ctx, "T-3", entity.Patch{Properties: set("code", "Z")})
		require.NoError(t, err)
		_, err = f.apply(ops)
		assert.Equal(t, []int{1}, refusedOps(t, err))
		assert.NotContains(t, f.get(t, row("T-2")).Properties, "code")
	})
}

// TestApply_LastFace pins that nothing is related to an entity whose last
// face the selection deletes.
func TestApply_LastFace(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		only := entity.Ref{ID: "G-9", Face: "draft"}
		require.NoError(t, f.st.CreateEntity(context.Background(), &entity.Entity{ID: only.ID, Type: "page", Face: only.Face}))
		relate := f.proposeLoose(t, relateOp("T-1", "see", "G-9"))[0]
		relate.Seq = 2
		_, err := f.apply(append(f.propose(t, deleteOp(only)), relate))
		assert.Equal(t, []int{2}, refusedOps(t, err))
		assert.False(t, f.hasEdge("T-1", "see", "G-9"))

		f.as(t, "alice", writemode.Propose)
		earlier := entitymanager.ChangeOp{Seq: 1, Kind: entitymanager.ChangeDelete, Type: "page", Ref: only}
		_, err = f.cs.Plan(f.ctx, []entitymanager.ChangeOp{earlier}, relateOp("T-1", "see", "G-9"))
		require.ErrorContains(t, err, "deletes")
		earlier.Ref.ID = "G-1"
		_, err = f.cs.Plan(f.ctx, []entitymanager.ChangeOp{earlier}, relateOp("T-1", "see", "G-1"))
		require.NoError(t, err, "another face stays")
	})
}

// TestApply_VersionsFinalState pins that a version holds the row as the
// transaction left it, also for a row that only a trigger changed.
func TestApply_VersionsFinalState(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.mustApply(t, f.propose(t, createTicket("Fresh"), patchOp("T-1", set("title", "Uno")),
			relateOp(newID, "in_project", "P-1"), relateOp("T-1", "in_project", "P-1"),
			relateOp("T-2", "in_project", "P-1")))
		assert.Len(t, f.log.linked, 3, "one version per row, with the trigger's value")
		for _, id := range f.log.linked {
			assert.Equal(t, "yes", id)
		}
		assert.Contains(t, f.log.entities, "update T-2 CS-1")
	})
}

func TestApply_ReportsAutomationWarnings(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		res, err := f.apply(f.propose(t, createTicket("Odd")))
		require.NoError(t, err)
		require.Len(t, res.Outcomes[0].Warnings, 1)
		assert.Equal(t, res.Outcomes[0].Warnings, (*f.outcomes)[0].Warnings)
	})
}

// TestApply_BlamesTheRightOp pins that a refusal names the op that holds the
// refused value, not another one on the same row.
func TestApply_BlamesTheRightOp(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	ops := f.propose(t, patchOp("T-1", set("hidden", "x")), patchOp("T-1", set("title", "Uno")))
	f.fields.denied["hidden"] = true
	_, err := f.apply(ops)
	assert.Equal(t, []int{1}, refusedOps(t, err))

	f.fields.denied = map[string]bool{"lane": true}
	ops = f.proposeCreated(t, set("lane", "x"))
	_, err = f.apply(ops)
	assert.Equal(t, []int{2}, refusedOps(t, err), "the patch of a create")
}

// proposeCreated proposes a ticket and then a patch of it, while nothing is
// denied.
func (f *applyFixture) proposeCreated(t *testing.T, values map[string]any) []entitymanager.ApplyOp {
	t.Helper()
	denied := f.fields.denied
	f.fields.denied = map[string]bool{}
	defer func() { f.fields.denied = denied }()
	return f.propose(t, createTicket("Fresh"), patchOp(newID, values))
}

func TestApply_RecordsEveryEditor(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	ops := f.propose(t, patchOp("T-1", set("title", "Uno")), patchOp("T-1", set("lane", "fast")))
	ops[0].EditedBy, ops[1].EditedBy = "alice", "carol"
	f.mustApply(t, ops)
	updates := f.auditOps(audit.OpUpdateEntity)
	require.Len(t, updates, 1)
	assert.Equal(t, "alice, carol", updates[0].ProposedBy.EditedBy)
}

// TestApply_ScopeClears pins that the reviewer agrees first to the relations
// that go because another one changes.
func TestApply_ScopeClears(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.seedEdge(t, "P-1", "has_heading", "H-1")
		f.seedEdge(t, "T-1", "area", "P-1")
		f.seedEdge(t, "T-1", "under_heading", "H-1")
		ops := f.propose(t, unrelateOp("T-1", "area", "P-1"))
		_, err := f.apply(ops)
		clears, ok := errors.AsType[*entitymanager.ClearsError](err)
		require.True(t, ok, "got %v", err)
		assert.Equal(t, []entity.RelationKey{edge("T-1", "under_heading", "H-1")}, clears.Relations)
		assert.True(t, f.hasEdge("T-1", "area", "P-1"))

		f.clears = clears.Relations
		res, err := f.apply(ops)
		require.NoError(t, err)
		require.Len(t, res.Outcomes[0].Warnings, 1, "it always says that hidden ones may go")
		assert.False(t, f.hasEdge("T-1", "area", "P-1"))
		assert.False(t, f.hasEdge("T-1", "under_heading", "H-1"))
	})
}

// TestApply_PanicRestoresChannels pins that a panic in the transaction puts
// detached channels back.
func TestApply_PanicRestoresChannels(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		if !store.TxRollsBack(f.st) {
			t.Skip("the delete stays on this store")
		}
		ops := f.propose(t, deleteOp(entity.Ref{ID: "G-1", Face: "draft"}))
		f.panics = true
		assert.Panics(t, func() { _, _ = f.apply(ops) })
		assert.Equal(t, []string{"G-1@draft"}, f.guard.undoneRefs())
	})
}

// TestApply_RemovedMeanwhile pins that a relation that went between the checks
// and the transaction is reported as already gone.
func TestApply_RemovedMeanwhile(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		f.seedEdge(t, "T-1", "depends-on", "T-2")
		ops := f.propose(t, unrelateOp("T-1", "depends-on", "T-2"), patchOp("T-1", set("title", "Uno")))
		f.hooks.onCall = func() {
			f.hooks.onCall = nil
			assert.NoError(t, f.mgr.DeleteRelation(f.ctx, edge("T-1", "depends-on", "T-2")))
		}
		assert.Equal(t, []string{entitymanager.OutcomeAlready, entitymanager.OutcomeApplied}, f.mustApply(t, ops))
	})
}

// TestApply_TooManyTakenAlong pins the limit on what the selected deletes take
// along.
func TestApply_TooManyTakenAlong(t *testing.T) {
	f := newApplyFixture(t, concBackends[0].open(t))
	ctx := context.Background()
	for i := range 1001 {
		id := fmt.Sprint("T-", 100+i)
		require.NoError(t, f.st.CreateEntity(ctx, &entity.Entity{ID: id, Type: "ticket"}))
		f.seedEdge(t, "T-3", "depends-on", id)
	}
	_, err := f.apply(f.propose(t, deleteOp(row("T-3"))))
	require.ErrorContains(t, err, "more than 1000 items")
	f.get(t, row("T-3"))
}

// TestApply_SoftDeletedStaysTaken pins that a soft-deleted row keeps its id and
// its unique values, as on an ordinary create.
func TestApply_SoftDeletedStaysTaken(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		if !entitymanager.SupportsSoftDelete(f.mgr) {
			t.Skip("no soft delete on this store")
		}
		withCode := createTicket("Coded")
		withCode.Values["code"] = "Q"
		ops := f.propose(t, withCode)
		gone := func(id string, values map[string]any) {
			require.NoError(t, f.st.CreateEntity(context.Background(),
				&entity.Entity{ID: id, Type: "ticket", Properties: values}))
			_, err := entitymanager.SoftDeleteEntity(f.ctx, f.mgr, id)
			require.NoError(t, err)
		}
		f.as(t, "alice", writemode.Live)
		gone("T-50", map[string]any{"title": "Holds the code", "code": "Q"})
		_, err := f.apply(ops)
		assert.Equal(t, []int{1}, refusedOps(t, err))

		f.as(t, "alice", writemode.Propose)
		ops = f.propose(t, createTicket("Fresh"))
		f.as(t, "alice", writemode.Live)
		gone(ops[0].Ref.ID, map[string]any{"title": "Holds the id"})
		_, err = f.apply(ops)
		assert.Equal(t, []int{1}, refusedOps(t, err))
	})
}

// TestApply_TwoCreatesOfOneRow: the reviewer picks one of two creates, with the
// changes on it.
func TestApply_TwoCreatesOfOneRow(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *applyFixture) {
		t.Helper()
		one := f.propose(t, createTicket("one"), patchOp(newID, map[string]any{"title": "one, changed"}))
		two := f.propose(t, createTicket("two"), patchOp(newID, map[string]any{"title": "two, changed"}))
		id := one[0].Ref.ID
		ops := slices.Concat(one, two)
		for i := range ops {
			ops[i].Seq, ops[i].Ref.ID = i+1, id
		}
		pick := func(seqs ...int) []entitymanager.ApplyOp {
			out := slices.Clone(ops)
			for i := range out {
				out[i].State = entitymanager.ChangeOther
				if slices.Contains(seqs, out[i].Seq) {
					out[i].State = entitymanager.ChangeSelected
				}
			}
			return out
		}
		_, err := f.apply(pick(1, 2, 3, 4))
		assert.Contains(t, refusedOps(t, err), 3)
		_, err = f.apply(pick(1, 3))
		assert.Equal(t, []int{3}, refusedOps(t, err))
		failed, _ := errors.AsType[*entitymanager.ApplyError](err)
		require.ErrorContains(t, failed.Ops[0].Err, "accept only one of them")
		assert.True(t, f.gone(id))
		f.mustApply(t, pick(3, 4))
		assert.Equal(t, "two, changed", f.get(t, row(id)).GetString("title"))
	})
}
