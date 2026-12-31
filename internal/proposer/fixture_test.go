package proposer_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/lua"
	"github.com/Sourcehaven-BV/rela/internal/mcp"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/kvproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/templating"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

var (
	_ mcp.EntityWriter   = (*proposer.Writer)(nil)
	_ lua.Mutator        = (*proposer.Writer)(nil)
	_ proposer.Mutations = (*proposer.Writer)(nil)
	_ proposer.Mutations = (*entitymanager.Manager)(nil)
	_ mcp.EntityWriter   = (*proposer.Switch)(nil)
	_ lua.Mutator        = (*proposer.Switch)(nil)
	_ proposer.Planner   = (*entitymanager.Changesets)(nil)
	_ proposer.Store     = proposals.Store(nil)
	_ proposer.IDs       = store.Store(nil)
)

const metaYAML = `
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
      ref: {type: external_ref, system: tracker}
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
  note:
    label: Note
    plural: notes
    id_prefix: "N-"
    id_type: manual
    properties:
      title: {type: string}
  asset:
    label: Asset
    plural: assets
    id_prefix: "A-"
    id_type: sequential
    properties:
      title: {type: string}
      code: {type: string, unique: true}
relations:
  about:
    label: about
    from: [ticket]
    to: [note]
  uses:
    label: uses
    from: [ticket, asset, page]
    to: [ticket, asset, page]
    properties:
      why: {type: string}
  depends-on:
    label: depends on
    from: [ticket]
    to: [ticket]
    properties:
      why: {type: string}
`

const policyYAML = `
roles:
  agent:
    read: ["ticket", "page", "note"]
    create: ["ticket", "note", "page@draft", "page@published"]
    update: ["ticket", "note", "page@draft", "page@published"]
    delete: ["ticket", "note", "page@draft", "page@published"]
assignments:
  alice: agent
  bob: agent
`

const source = "mcp"

var t0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) pass(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type templater struct{}

func (templater) EntityTemplate(context.Context, string, string) (*templating.Template, error) {
	return nil, nil //nolint:nilnil // miss is not an error at this layer
}

func (templater) RelationTemplate(context.Context, string) (*templating.Template, error) {
	return nil, nil //nolint:nilnil // miss is not an error at this layer
}

// reserved answers from the proposal store, as production does.
type reserved struct {
	store proposals.Store
	clock *clock
}

func (r reserved) HighestReserved(ctx context.Context, _ store.Store, prefix string) (int, error) {
	return r.store.HighestReserved(ctx, prefix, r.clock.Now())
}

// hooked is the proposal store with a place to break in. Each hook runs before
// its call, outside the lock, and an error from it replaces the call.
type hooked struct {
	proposals.Store

	mu       sync.Mutex
	onAppend func() error
	// afterAppend runs after a successful append.
	afterAppend  func()
	onRemove     func() error
	onTransition func() error
	// lostAnswer makes Transition fail after it was done.
	lostAnswer error
	// beforeLost runs before that failure.
	beforeLost func()
	creates    int
	// appended holds the ops of every append that was done.
	appended [][]proposals.Op
}

func (h *hooked) set(fn func(h *hooked)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn(h)
}

func (h *hooked) run(pick func() func() error) error {
	h.mu.Lock()
	fn := pick()
	h.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (h *hooked) Create(ctx context.Context, cs proposals.Changeset, now time.Time) (proposals.Changeset, error) {
	h.set(func(h *hooked) { h.creates++ })
	return h.Store.Create(ctx, cs, now)
}

func (h *hooked) Append(
	ctx context.Context, id string, p proposals.Proposer, source string, revision int64, ops []proposals.Op, now time.Time,
) (proposals.Changeset, error) {
	if err := h.run(func() func() error { return h.onAppend }); err != nil {
		return proposals.Changeset{}, err
	}
	cs, err := h.Store.Append(ctx, id, p, source, revision, ops, now)
	if err == nil {
		h.mu.Lock()
		h.appended = append(h.appended, ops)
		fn := h.afterAppend
		h.mu.Unlock()
		if fn != nil {
			fn()
		}
	}
	return cs, err
}

func (h *hooked) RemoveLast(
	ctx context.Context, id string, p proposals.Proposer, source string, revision int64, seq int, now time.Time,
) (proposals.Changeset, error) {
	if err := h.run(func() func() error { return h.onRemove }); err != nil {
		return proposals.Changeset{}, err
	}
	return h.Store.RemoveLast(ctx, id, p, source, revision, seq, now)
}

func (h *hooked) Transition(
	ctx context.Context, id string, p proposals.Proposer, from []proposals.Status, to proposals.Status,
	expires, now time.Time,
) (proposals.Changeset, error) {
	if err := h.run(func() func() error { return h.onTransition }); err != nil {
		return proposals.Changeset{}, err
	}
	cs, err := h.Store.Transition(ctx, id, p, from, to, expires, now)
	if err == nil && h.lostAnswer != nil {
		if h.beforeLost != nil {
			h.beforeLost()
		}
		return proposals.Changeset{}, h.lostAnswer
	}
	return cs, err
}

// Discard and Get answer as a database does when the time of ctx is up.
func (h *hooked) Discard(ctx context.Context, id string, p proposals.Proposer, source string, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return h.Store.Discard(ctx, id, p, source, now)
}

func (h *hooked) Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error) {
	if err := ctx.Err(); err != nil {
		return proposals.Changeset{}, err
	}
	return h.Store.Get(ctx, id, now)
}

// fixture is a project with T-1, T-2 (T-1 depends on T-2), the hidden vault
// V-1 and the pages P-1 and P-2 with both faces. alice and bob may propose.
type fixture struct {
	st    *memstore.MemStore
	props *hooked
	aud   *audit.Memory
	clock *clock
	acl   acl.ACL
	deps  proposer.Deps
	mgr   *entitymanager.Manager
	w     *proposer.Writer

	meta *metamodel.Metamodel
	kv   proposals.Store
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWith(t, newKVProposals(t))
}

func newKVProposals(t *testing.T) proposals.Store {
	t.Helper()
	fs := storage.NewMemFS()
	require.NoError(t, fs.MkdirAll("/root", 0o755))
	root, err := rooted.New(fs, "/root")
	require.NoError(t, err)
	kv, err := kvproposals.New(state.NewFSKV(root), filelock.ProcessPrivate{})
	require.NoError(t, err)
	return kv
}

// newFixtureWith is [newFixture] on the proposal store props.
func newFixtureWith(t *testing.T, props proposals.Store) *fixture {
	t.Helper()
	ctx := context.Background()
	f := &fixture{st: memstore.New(), aud: audit.NewMemory(), clock: &clock{now: t0}, kv: props}
	var err error
	f.meta, err = metamodel.Parse([]byte(metaYAML))
	require.NoError(t, err)
	f.props = &hooked{Store: f.kv}
	f.deps = proposer.Deps{Store: f.props, IDs: f.st, Audit: f.aud, Limiter: proposer.NewLimiter(), Clock: f.clock,
		Lifetimes: func() (time.Duration, time.Duration) { return openFor, submittedFor },
	}
	f.load(t, policyYAML)

	for _, e := range []*entity.Entity{
		{ID: "T-1", Type: "ticket", Content: "stored body", Properties: map[string]any{
			"title": "stored title", "points": 3,
			"steps": []any{map[string]any{"key": "a", "text": "stored step"}},
		}},
		{ID: "T-2", Type: "ticket", Properties: map[string]any{"title": "Two"}},
		{ID: "N-1", Type: "note", Properties: map[string]any{"title": "Note"}},
		{ID: "V-1", Type: "vault", Properties: map[string]any{"title": "Hidden"}},
		{ID: "P-1", Type: "page", Face: "draft", Properties: map[string]any{"title": "Draft"}},
		{ID: "P-1", Type: "page", Face: "published", Properties: map[string]any{"title": "Live"}},
		{ID: "P-2", Type: "page", Face: "draft", Properties: map[string]any{"title": "Draft"}},
		{ID: "P-2", Type: "page", Face: "published", Properties: map[string]any{"title": "Live"}},
	} {
		require.NoError(t, f.st.CreateEntity(ctx, e))
	}
	_, err = f.st.CreateRelation(ctx, entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}, nil)
	require.NoError(t, err)
	return f
}

// load makes the manager and the writer again with policy, as a reload does.
func (f *fixture) load(t *testing.T, policy string) {
	t.Helper()
	parsed, err := acl.LoadPolicyBytes([]byte(policy))
	require.NoError(t, err)
	f.acl, err = acl.NewDeclarative(parsed, aclstore.MustNewGraph(f.st), f.st,
		acl.WithPrincipalLookup(aclstore.MustNewPrincipalLookup(f.st)))
	require.NoError(t, err)
	seesAll, err := entitymanager.NewAllowAllCopyVisibility(f.st)
	require.NoError(t, err)
	machines, err := transitions.CompileTransitions(f.meta)
	require.NoError(t, err)
	f.mgr, err = entitymanager.New(entitymanager.Deps{
		Store: f.st, Meta: f.meta, Templater: templater{}, Audit: f.aud, ACL: f.acl, Transitions: machines,
		FieldGate: entitymanager.AllowAllFieldGate{}, AnchorGuard: entitymanager.NopAnchorGuard{},
		ReservedIDs: reserved{store: f.kv, clock: f.clock},
		Copies:      entitymanager.CopyDeps{ReadGate: entitymanager.AllowAllCopyReadGate{}, Visibility: seesAll},
	})
	require.NoError(t, err)
	f.deps.Planner, err = entitymanager.NewChangesets(f.mgr)
	require.NoError(t, err)
	f.w, err = proposer.New(f.deps)
	require.NoError(t, err)
}

// as returns a ctx for p in proposal mode.
func (f *fixture) as(t *testing.T, p principal.Principal) context.Context {
	t.Helper()
	ctx := writemode.With(principal.With(context.Background(), p), writemode.Propose)
	return acltest.Bind(ctx, t, f.acl)
}

func (f *fixture) alice(t *testing.T) context.Context {
	t.Helper()
	return f.as(t, principal.Principal{User: "alice", Tool: principal.ToolMCP})
}

// live returns a ctx of alice that writes.
func (f *fixture) live(t *testing.T) context.Context {
	t.Helper()
	ctx := principal.With(context.Background(), principal.Principal{User: "alice", Tool: principal.ToolMCP})
	return acltest.Bind(ctx, t, f.acl)
}

// open returns a ctx of alice with a new stored session.
func (f *fixture) open(t *testing.T) (context.Context, *proposer.Session, *proposer.Call) {
	t.Helper()
	ctx := f.alice(t)
	s, err := f.w.OpenChangeset(ctx, source, "")
	require.NoError(t, err)
	ctx, call := proposer.WithSession(ctx, s)
	return ctx, s, call
}

func (f *fixture) stored(t *testing.T, id string) proposals.Changeset {
	t.Helper()
	cs, err := f.props.Get(context.Background(), id, f.clock.Now())
	require.NoError(t, err)
	return cs
}

// rows reads the graph as the principal on ctx may under policy.
func (f *fixture) rows(t *testing.T, policy string) boundRows {
	t.Helper()
	parsed, err := acl.LoadPolicyBytes([]byte(policy))
	require.NoError(t, err)
	d, err := acl.NewDeclarative(parsed, aclstore.MustNewGraph(f.st), f.st)
	require.NoError(t, err)
	gate, err := visibility.NewDeclarativeGate(d, store.TrivialScope())
	require.NoError(t, err)
	reader, err := visibility.NewPolicyReader(gate, visibility.NopRedactor{}, f.st)
	require.NoError(t, err)
	rows, err := visibility.NewScriptReader(reader, f.st, nil)
	require.NoError(t, err)
	return boundRows{reader: rows.WithWorld(visibility.WorldOf(store.TrivialScope())), bind: func(ctx context.Context) context.Context {
		return acltest.Bind(ctx, t, d)
	}}
}

type boundRows struct {
	reader *visibility.ScriptReader
	bind   func(context.Context) context.Context
}

func (r boundRows) WriteTarget(ctx context.Context, addr string) (entity.Ref, error) {
	return r.reader.WriteTarget(r.bind(ctx), addr)
}

func (r boundRows) Family(ctx context.Context, id string) (visibility.Family, bool, error) {
	return r.reader.Family(r.bind(ctx), id)
}

func (r boundRows) ResolveHeadersErr(
	ctx context.Context, refs []entity.Ref,
) (map[entity.Ref]visibility.ResolvedHeader, error) {
	return r.reader.ResolveHeadersErr(r.bind(ctx), refs)
}

func (f *fixture) requireNone(t *testing.T) {
	t.Helper()
	got, _, err := f.props.List(context.Background(), proposals.Filter{}, proposals.Page{}, f.clock.Now())
	require.NoError(t, err)
	require.Empty(t, got, "nothing is stored")
}

func (f *fixture) denied() []audit.Record {
	var out []audit.Record
	for _, r := range f.aud.Records() {
		if r.Op == audit.OpDeniedWrite {
			out = append(out, r)
		}
	}
	return out
}

func ticket(title string) *entity.Entity {
	return &entity.Entity{Type: "ticket", Properties: map[string]any{"title": title}}
}

func setTitle(title string) entity.Patch {
	return entity.Patch{Properties: map[string]any{"title": title}}
}

// openFor and submittedFor are the lifetimes the fixture configures. They
// differ from the schema defaults, so a test that sees them proves the writer
// asked [proposer.Deps.Lifetimes].
const (
	openFor      = 3 * 24 * time.Hour
	submittedFor = 11 * 24 * time.Hour
)
