package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild/appbuildtest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

// openEdges is the relation gate of a transport without one.
type openEdges struct{}

func (openEdges) RelationCreatable(context.Context, *entity.Entity, string) (bool, error) {
	return true, nil
}

func (openEdges) RelationRemovable(context.Context, *entity.Entity, string) (bool, error) {
	return true, nil
}

// newProposingDeps is [newTestDeps] with a proposer over its entity manager,
// as the wiring makes one.
func newProposingDeps(
	t *testing.T, meta *metamodel.Metamodel, st *memstore.MemStore, wrap ...func(proposals.Store) proposals.Store,
) Deps {
	t.Helper()
	kept := appbuildtest.ProposalStore(t)
	for _, w := range wrap {
		kept = w(kept)
	}
	deps := newTestDeps(t, meta, st, appbuildtest.WithReservedIDs(kept))
	mgr, ok := deps.EntityManager.(*entitymanager.Manager)
	require.True(t, ok)
	planner, err := entitymanager.NewChangesets(mgr, openEdges{})
	require.NoError(t, err)
	w, err := proposer.New(proposer.Deps{
		Planner: planner, Store: kept, IDs: st, Audit: audit.Nop{}, Limiter: proposer.NewLimiter(),
		Clock: proposer.SystemClock{},
	})
	require.NoError(t, err)
	sw, err := proposer.NewSwitch(mgr, w)
	require.NoError(t, err)
	deps.EntityManager, deps.Proposals = sw, w
	return deps
}

// proposeFixture is one project with its proposals, to connect clients to.
type proposeFixture struct {
	st   *memstore.MemStore
	deps Deps
}

func newProposeFixture(t *testing.T) proposeFixture {
	t.Helper()
	meta, st := makeTestFixture(t)
	return proposeFixture{st: st, deps: newProposingDeps(t, meta, st)}
}

func (f proposeFixture) server(t *testing.T, user string, opts ...Option) *Server {
	t.Helper()
	opts = append([]Option{
		WithWriteMode(writemode.Propose), WithPrincipal(principal.Principal{User: user, Tool: principal.ToolMCP}),
	}, opts...)
	srv, err := NewServer(f.deps, "test", opts...)
	require.NoError(t, err)
	return srv
}

var changesetIDPattern = regexp.MustCompile(`of proposal (\S+):`)

// propose calls a tool that must propose, and returns the changeset id.
func propose(t *testing.T, srv *Server, name, args string) string {
	t.Helper()
	text, isErr := callTool(t, srv, name, args)
	require.False(t, isErr, text)
	require.Contains(t, text, "PROPOSED, not written")
	found := changesetIDPattern.FindStringSubmatch(text)
	require.Len(t, found, 2, text)
	return found[1]
}

func refused(t *testing.T, srv *Server, name, args string) string {
	t.Helper()
	text, isErr := callTool(t, srv, name, args)
	require.True(t, isErr, text)
	return text
}

const createRequirement = `{"type":"requirement","properties":{"title":"New"}`

func TestPropose_HTTP(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	srv := f.server(t, "alice")

	first := propose(t, srv, "create_entity", createRequirement+`}`)
	assert.NotEqual(t, first, propose(t, srv, "create_entity", createRequirement+`}`), "each call starts a proposal")

	text, isErr := callTool(t, srv, "show_changeset", `{"changeset":"`+first+`"}`)
	require.False(t, isErr, text)
	var view changesetView
	require.NoError(t, json.Unmarshal([]byte(text), &view))
	require.Len(t, view.Changes, 1)
	created := view.Changes[0].Target

	named := `"changeset":"` + first + `"}`
	assert.Equal(t, first, propose(t, srv, "create_relation", `{"from":"DEC-001","type":"addresses","to":"`+created+`",`+named))
	assert.Equal(t, first, propose(t, srv, "update_entity", `{"id":"`+created+`","properties":{"status":"draft"},`+named))
	assert.Equal(t, first, propose(t, srv, "delete_relation", `{"from":"DEC-001","type":"addresses","to":"REQ-001",`+named))
	assert.Equal(t, first, propose(t, srv, "delete_entity", `{"id":"REQ-002",`+named))

	assert.Contains(t, refused(t, srv, "show_entity", `{"id":"`+created+`"}`), "not found", "a read shows the graph")
	_, err := f.st.GetEntity(t.Context(), entity.Ref{ID: "REQ-002"})
	require.NoError(t, err, "nothing was deleted")
	rels, err := f.st.CountRelations(t.Context(), store.RelationQuery{})
	require.NoError(t, err)
	assert.Equal(t, 1, rels, "no relation was added or removed")

	text, isErr = callTool(t, srv, "submit_changeset", `{`+named)
	require.False(t, isErr, text)
	assert.Contains(t, text, "Submitted proposal "+first+" with 5 change(s)")
	assert.Contains(t, refused(t, srv, "delete_entity", `{"id":"REQ-003",`+named), "no longer open")
	text, isErr = callTool(t, srv, "withdraw_changeset", `{`+named)
	require.False(t, isErr, text)
}

// TestPropose_Stdio pins that the one client of a stdio server keeps adding
// to one proposal, and gets a new one when that one is done, also when it
// ended outside the session and after a reload.
func TestPropose_Stdio(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	srv := f.server(t, "alice", WithKeptChangeset())

	refused(t, srv, "create_entity", `{"type":"nope","properties":{}}`)
	first := propose(t, srv, "create_entity", createRequirement+`}`)
	assert.Equal(t, first, propose(t, srv, "create_entity", createRequirement+`}`))
	require.NoError(t, srv.ReloadDeps(f.deps))
	assert.Equal(t, first, propose(t, srv, "delete_entity", `{"id":"REQ-002"}`))
	text, isErr := callTool(t, srv, "submit_changeset", `{"changeset":"`+first+`"}`)
	require.False(t, isErr, text)

	second := propose(t, srv, "create_entity", createRequirement+`}`)
	assert.NotEqual(t, first, second)
	other := f.server(t, "alice", WithKeptChangeset())
	text, isErr = callTool(t, other, "withdraw_changeset", `{"changeset":"`+second+`"}`)
	require.False(t, isErr, text)
	third := propose(t, srv, "create_entity", createRequirement+`}`)
	assert.NotContains(t, []string{first, second}, third)
}

// TestPropose_StdioNamedChangeset pins that a call that names another own
// proposal makes that the one the next call adds to, as the answer says.
func TestPropose_StdioNamedChangeset(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	srv, other := f.server(t, "alice", WithKeptChangeset()), f.server(t, "alice", WithKeptChangeset())
	first := propose(t, srv, "create_entity", createRequirement+`}`)
	second := propose(t, other, "create_entity", createRequirement+`}`)
	require.NotEqual(t, first, second)

	text, isErr := callTool(t, srv, "create_entity", createRequirement+`,"changeset":"`+second+`"}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, "of proposal "+second)
	assert.Contains(t, text, "Your next change goes into the same proposal")
	assert.Equal(t, second, propose(t, srv, "create_entity", createRequirement+`}`))

	refused(t, srv, "create_entity", createRequirement+`,"changeset":"CS-ZZZZZZ"}`)
	assert.Equal(t, second, propose(t, srv, "create_entity", createRequirement+`}`), "a failed call changes nothing")
	text, isErr = callTool(t, srv, "withdraw_changeset", `{"changeset":"`+second+`"}`)
	require.False(t, isErr, text)
	assert.Contains(t, refused(t, srv, "create_entity", createRequirement+`,"changeset":"`+second+`"}`), "no proposal")
	assert.NotContains(t, []string{first, second}, propose(t, srv, "create_entity", createRequirement+`}`))
}

// stuckStore stores the first op, deletes its entity and then refuses to take
// the op out, so that its call fails and leaves a stored changeset.
type stuckStore struct {
	proposals.Store

	gone func()
	id   string
}

func (s *stuckStore) Append(
	ctx context.Context, id string, p proposals.Proposer, source string, revision int64, ops []proposals.Op, now time.Time,
) (proposals.Changeset, error) {
	cs, err := s.Store.Append(ctx, id, p, source, revision, ops, now)
	if s.id == "" {
		s.id = id
		s.gone()
	}
	return cs, err
}

func (s *stuckStore) RemoveLast(
	context.Context, string, proposals.Proposer, string, int64, int, time.Time,
) (proposals.Changeset, error) {
	return proposals.Changeset{}, errors.New("connection reset")
}

// TestPropose_StdioStoredWithoutReceipt pins that a proposal that was stored by
// a failed call is replaced once it is gone.
func TestPropose_StdioStoredWithoutReceipt(t *testing.T) {
	t.Parallel()
	meta, st := makeTestFixture(t)
	stuck := &stuckStore{gone: func() {
		_, err := st.DeleteFamily(context.Background(), "REQ-001", true)
		assert.NoError(t, err)
	}}
	f := proposeFixture{st: st, deps: newProposingDeps(t, meta, st, func(kept proposals.Store) proposals.Store {
		stuck.Store = kept
		return stuck
	})}
	srv := f.server(t, "alice", WithKeptChangeset())
	refused(t, srv, "update_entity", `{"id":"REQ-001","properties":{"title":"x"}}`)
	require.NotEmpty(t, stuck.id)
	text, isErr := callTool(t, f.server(t, "alice", WithKeptChangeset()), "withdraw_changeset",
		`{"changeset":"`+stuck.id+`"}`)
	require.False(t, isErr, text)
	assert.NotEqual(t, stuck.id, propose(t, srv, "create_entity", createRequirement+`}`))
}

// TestPropose_ShowHidesWhatIsGone pins that show_changeset reads the rows it
// names as the caller does.
func TestPropose_ShowHidesWhatIsGone(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	srv := f.server(t, "alice")
	id := propose(t, srv, "update_entity", `{"id":"REQ-001","properties":{"title":"x"}}`)
	show := func() string {
		t.Helper()
		text, isErr := callTool(t, srv, "show_changeset", `{"changeset":"`+id+`"}`)
		require.False(t, isErr, text)
		return text
	}
	assert.Contains(t, show(), `"REQ-001"`)
	assert.Contains(t, show(), `"state"`)
	_, err := f.st.DeleteFamily(t.Context(), "REQ-001", true)
	require.NoError(t, err)
	assert.NotContains(t, show(), "REQ-001")
	assert.NotContains(t, show(), `"state"`)
	assert.Contains(t, show(), "(not available)")
}

// TestPropose_StdioConcurrentCalls pins that the first calls of a stdio client
// share one proposal when they come in together.
func TestPropose_StdioConcurrentCalls(t *testing.T) {
	t.Parallel()
	srv := newProposeFixture(t).server(t, "alice", WithKeptChangeset())
	const calls = 4
	texts := make([]string, calls)
	var wg sync.WaitGroup
	for i := range calls {
		wg.Go(func() { texts[i], _ = callTool(t, srv, "create_entity", createRequirement+`}`) })
	}
	wg.Wait()
	ids := map[string]bool{}
	for _, text := range texts {
		found := changesetIDPattern.FindStringSubmatch(text)
		require.Len(t, found, 2, text)
		ids[found[1]] = true
	}
	assert.Len(t, ids, 1)
}

// TestPropose_ForeignLooksMissing pins that a proposal of someone else answers
// as one that does not exist.
func TestPropose_ForeignLooksMissing(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	id := propose(t, f.server(t, "alice"), "create_entity", createRequirement+`}`)
	same := func(t *testing.T, srv *Server, tool, args string) {
		t.Helper()
		foreign := refused(t, srv, tool, args+`"changeset":"`+id+`"}`)
		assert.Equal(t, refused(t, srv, tool, args+`"changeset":"CS-ZZZZZZ"}`), foreign)
	}

	t.Run("other user", func(t *testing.T) {
		t.Parallel()
		bob := f.server(t, "bob")
		same(t, bob, "create_entity", createRequirement+`,`)
		for _, tool := range []string{"show_changeset", "submit_changeset", "withdraw_changeset"} {
			same(t, bob, tool, `{`)
		}
		text, isErr := callTool(t, bob, "show_changeset", `{}`)
		require.False(t, isErr, text)
		assert.NotContains(t, text, id)
	})
	t.Run("own, over another transport", func(t *testing.T) {
		t.Parallel()
		stdio := f.server(t, "alice", WithKeptChangeset())
		same(t, stdio, "create_entity", createRequirement+`,`)
		for _, tool := range []string{"show_changeset", "submit_changeset", "withdraw_changeset"} {
			same(t, stdio, tool, `{`)
		}
		text, isErr := callTool(t, stdio, "show_changeset", `{}`)
		require.False(t, isErr, text)
		assert.NotContains(t, text, id)
	})
}

func TestPropose_LiveClient(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	srv := f.server(t, "alice", WithWriteMode(writemode.Live))
	text, isErr := callTool(t, srv, "create_entity", createRequirement+`}`)
	require.False(t, isErr, text)
	assert.NotContains(t, text, "PROPOSED")

	before, err := f.st.CountEntities(t.Context(), store.EntityQuery{Faces: store.AllFaces()})
	require.NoError(t, err)
	assert.Contains(t, refused(t, srv, "create_entity", createRequirement+`,"changeset":"CS-1"}`), "nothing was written")
	after, err := f.st.CountEntities(t.Context(), store.EntityQuery{Faces: store.AllFaces()})
	require.NoError(t, err)
	assert.Equal(t, before, after)
}

func TestPropose_ChangesetArgumentType(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	for _, mode := range []writemode.Mode{writemode.Live, writemode.Propose} {
		srv := f.server(t, "alice", WithWriteMode(mode))
		assert.Contains(t, refused(t, srv, "create_entity", createRequirement+`,"changeset":7}`), "not a string")
	}
}

// failingWriter runs the write and then does after with its result.
type failingWriter struct {
	EntityWriter

	after func(*entity.CreateResult, error) (*entity.CreateResult, error)
	skip  bool
}

func (w failingWriter) CreateEntity(
	ctx context.Context, e *entity.Entity, opts entity.CreateOptions,
) (*entity.CreateResult, error) {
	if w.skip {
		return &entity.CreateResult{Entity: e}, nil
	}
	return w.after(w.EntityWriter.CreateEntity(ctx, e, opts))
}

// TestPropose_ReceiptDecides pins that the answer follows what was recorded,
// and not what the handler says.
func TestPropose_ReceiptDecides(t *testing.T) {
	t.Parallel()
	t.Run("the handler fails after the change", func(t *testing.T) {
		t.Parallel()
		f := newProposeFixture(t)
		f.deps.EntityManager = failingWriter{
			EntityWriter: f.deps.EntityManager,
			after: func(*entity.CreateResult, error) (*entity.CreateResult, error) {
				return nil, errors.New("too late")
			},
		}
		srv := f.server(t, "alice")
		id := propose(t, srv, "create_entity", createRequirement+`}`)
		text, isErr := callTool(t, srv, "show_changeset", `{"changeset":"`+id+`"}`)
		require.False(t, isErr, text)
		assert.Contains(t, text, `"change_count": 1`)
	})
	t.Run("the handler succeeds without one", func(t *testing.T) {
		t.Parallel()
		f := newProposeFixture(t)
		f.deps.EntityManager = failingWriter{EntityWriter: f.deps.EntityManager, skip: true}
		assert.Contains(t, refused(t, f.server(t, "alice"), "create_entity", createRequirement+`}`), "nothing was proposed")
	})
}

// TestPropose_NoValues pins that show_changeset names properties and gives no
// values.
func TestPropose_NoValues(t *testing.T) {
	t.Parallel()
	srv := newProposeFixture(t).server(t, "alice")
	id := propose(t, srv, "update_entity", `{"id":"REQ-001","properties":{"status":"sekrit"},"content":"hidden text"}`)
	text, isErr := callTool(t, srv, "show_changeset", `{"changeset":"`+id+`"}`)
	require.False(t, isErr, text)
	assert.Contains(t, text, `"status"`)
	for _, value := range []string{"sekrit", "hidden text", "accepted"} {
		assert.NotContains(t, text, value)
	}
}

// TestPropose_Registration pins that without proposals no tool mentions them.
func TestPropose_Registration(t *testing.T) {
	t.Parallel()
	meta, st := makeTestFixture(t)
	for _, with := range []bool{false, true} {
		deps := newTestDeps(t, meta, st)
		if with {
			deps = newProposingDeps(t, meta, st)
		}
		srv := proposeFixture{deps: deps}.server(t, "alice")
		listed, rpcErr := dispatch(t, srv, "tools/list", `{}`)
		require.Nil(t, rpcErr)
		var list struct {
			Tools []struct {
				Name        string
				InputSchema struct{ Properties map[string]any }
			}
		}
		require.NoError(t, json.Unmarshal(listed, &list))
		var takes []string
		for _, tool := range list.Tools {
			if _, has := tool.InputSchema.Properties[changesetArg]; has {
				takes = append(takes, tool.Name)
			}
		}
		if with {
			assert.ElementsMatch(t, slices.Concat(proposeTools, []string{"show_changeset"}), takes)
		} else {
			assert.Empty(t, takes)
		}
	}
}

// TestPropose_ReloadWithoutProposals pins that a reload that takes proposals
// away closes the registered tools.
func TestPropose_ReloadWithoutProposals(t *testing.T) {
	t.Parallel()
	f := newProposeFixture(t)
	srv := f.server(t, "alice")
	deps := f.deps
	deps.Proposals = nil
	require.NoError(t, srv.ReloadDeps(deps))
	assert.Contains(t, refused(t, srv, "create_entity", createRequirement+`}`), writemode.Reason)
	assert.Contains(t, refused(t, srv, "submit_changeset", `{"changeset":"CS-1"}`), writemode.Reason)
	assert.Contains(t, refused(t, srv, "show_changeset", `{}`), "no longer takes proposals")
}
