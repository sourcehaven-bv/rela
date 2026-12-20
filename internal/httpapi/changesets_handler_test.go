package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/kvproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	"github.com/Sourcehaven-BV/rela/internal/visibility"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

// countedProposals counts the calls of the proposal store.
type countedProposals struct {
	proposals.Store

	mu    sync.Mutex
	calls int
}

func (c *countedProposals) count() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
}

func (c *countedProposals) List(
	ctx context.Context, f proposals.Filter, pg proposals.Page, now time.Time,
) ([]proposals.Summary, string, error) {
	c.count()
	return c.Store.List(ctx, f, pg, now)
}

func (c *countedProposals) Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error) {
	c.count()
	return c.Store.Get(ctx, id, now)
}

// unusedPlanner is a planner the read routes never call.
type unusedPlanner struct{}

func (unusedPlanner) Readable(context.Context, []entity.Ref) (map[entity.Ref]bool, error) {
	return nil, errors.New("not used")
}

func (unusedPlanner) Plan(
	context.Context, []entitymanager.ChangeOp, entitymanager.ChangeOp,
) (entitymanager.PlannedOp, error) {
	return entitymanager.PlannedOp{}, errors.New("not used")
}

type unusedIDs struct{}

func (unusedIDs) IDTakenFolded(context.Context, string, string) (bool, error) { return false, nil }

// changesetFixture is an App with the changeset routes over a proposal store.
type changesetFixture struct {
	app  *App
	d    *acl.Declarative
	kept *countedProposals
	ctr  func() int
}

func newChangesetFixture(t *testing.T, tickets int) changesetFixture {
	t.Helper()
	app, counting, d, _ := newBudgetAppPadded(t, tickets, 0, memstore.New(), budgetMeta())
	fs := storage.NewMemFS()
	require.NoError(t, fs.MkdirAll("/p", 0o755))
	root, err := rooted.New(fs, "/p")
	require.NoError(t, err)
	kv, err := kvproposals.New(state.NewFSKV(root), filelock.ProcessPrivate{})
	require.NoError(t, err)
	kept := &countedProposals{Store: kv}
	w, err := proposer.New(proposer.Deps{
		Planner: unusedPlanner{}, Store: kept, IDs: unusedIDs{}, Audit: audit.Nop{},
		Limiter: proposer.NewLimiter(), Clock: proposer.SystemClock{},
		Lifetimes: (*metamodel.Metamodel)(nil).ProposalLifetimes,
	})
	require.NoError(t, err)
	require.NoError(t, SetChangesets(app, w))
	counting.Reset()
	return changesetFixture{app: app, d: d, kept: kept, ctr: func() int { return counting.Cost().Calls }}
}

// propose stores a withdrawn changeset of user over the remote MCP source,
// with ops. Withdrawn ones do not count to the cap of open changesets.
func (f changesetFixture) propose(t *testing.T, user string, n int, ops ...proposals.Op) string {
	t.Helper()
	if len(ops) == 0 {
		ops = []proposals.Op{proposalstest.PatchOp("TKT-0001")}
	}
	p := principal.Principal{User: user, Tool: principal.ToolDataEntry}
	identity, err := proposer.IdentityOf(p, proposer.SourceRemoteMCP)
	require.NoError(t, err)
	userKey, err := proposer.UserKeyOf(p)
	require.NoError(t, err)
	who := proposals.Proposer{Identity: identity, UserKey: userKey, User: user, Tool: p.Tool}
	now := time.Now()
	cs := proposalstest.NewChangeset(who, n)
	cs.Source, cs.Expires = proposer.SourceRemoteMCP, now.Add(24*time.Hour)
	stored, err := f.kept.Create(context.Background(), cs, now)
	require.NoError(t, err)
	_, err = f.kept.Append(context.Background(), cs.ID, who, cs.Source, stored.Revision, ops, now)
	require.NoError(t, err)
	_, err = f.kept.Transition(context.Background(), cs.ID, who,
		[]proposals.Status{proposals.StatusOpen}, proposals.StatusSubmitted, cs.Expires, now)
	require.NoError(t, err)
	_, err = f.kept.Transition(context.Background(), cs.ID, who,
		[]proposals.Status{proposals.StatusSubmitted}, proposals.StatusWithdrawn, cs.Expires, now)
	require.NoError(t, err)
	return cs.ID
}

func (f changesetFixture) get(t *testing.T, user, path string, mode writemode.Mode) *httptest.ResponseRecorder {
	t.Helper()
	ctx := context.Background()
	if user != "" {
		ctx = gateCtxFor(principalCtx(user), t, f.d)
	}
	ctx = writemode.With(ctx, mode)
	req := httptest.NewRequest(http.MethodGet, path, http.NoBody).WithContext(ctx)
	rec := httptest.NewRecorder()
	f.app.changesets.handleV1Changesets(rec, req)
	return rec
}

func TestChangesetAPI_Mine(t *testing.T) {
	f := newChangesetFixture(t, 3)
	id := f.propose(t, "P1", 1,
		proposalstest.PatchOp("TKT-0001"), proposalstest.PatchOp("TKT-9999"), proposalstest.CreateOp("TKT-0100"))
	f.propose(t, "P2", 2)

	rec := f.get(t, "P1", ownChangesetsPath, writemode.Propose)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var list v1.ChangesetList
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Changesets, 1, "only the caller's own")
	assert.Equal(t, id, list.Changesets[0].ID)
	assert.Equal(t, 3, list.Changesets[0].Changes)

	rec = f.get(t, "P1", ownChangesetsPath+"/"+id, writemode.Propose)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var cs v1.Changeset
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &cs))
	require.Len(t, cs.Ops, 3)
	assert.Equal(t, 3, cs.Changes)
	assert.Equal(t, "TKT-0001", cs.Ops[0].Target)
	assert.Equal(t, []string{"title"}, cs.Ops[0].Properties)
	assert.Equal(t, string(proposals.OpPending), cs.Ops[0].State)
	assert.Equal(t, "(not available)", cs.Ops[1].Target, "a target the caller cannot read")
	assert.Empty(t, cs.Ops[1].State)
	assert.Equal(t, "TKT-0100", cs.Ops[2].Target, "an own create")
}

func TestChangesetAPI_UniformNotFound(t *testing.T) {
	f := newChangesetFixture(t, 1)
	theirs := f.propose(t, "P2", 1)
	missing := f.get(t, "P1", ownChangesetsPath+"/CS-ZZZZZZ", writemode.Live)
	foreign := f.get(t, "P1", ownChangesetsPath+"/"+theirs, writemode.Live)
	malformed := f.get(t, "P1", ownChangesetsPath+"/not-an-id", writemode.Live)
	for _, rec := range []*httptest.ResponseRecorder{missing, foreign, malformed} {
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Equal(t, withoutInstance(t, missing.Body.String()), withoutInstance(t, rec.Body.String()))
	}
	assert.Equal(t, http.StatusNotFound, f.get(t, "P1", changesetsPath, writemode.Live).Code,
		"the reviewer routes are not served yet")
	assert.Equal(t, http.StatusNotFound, f.get(t, "P1", changesetsPath+"/"+theirs, writemode.Live).Code)
}

func TestChangesetAPI_RefusesWithoutIdentity(t *testing.T) {
	f := newChangesetFixture(t, 1)
	f.propose(t, "P1", 1)
	for _, path := range []string{ownChangesetsPath, ownChangesetsPath + "/CS-000001"} {
		for _, user := range []string{"", "P1\xff"} {
			rec := f.get(t, user, path, writemode.Live)
			assert.Equal(t, http.StatusForbidden, rec.Code, "%s as %q", path, user)
			assert.Contains(t, rec.Body.String(), "no_identity")
		}
	}
}

func TestChangesetAPI_OnlyGet(t *testing.T) {
	f := newChangesetFixture(t, 1)
	req := httptest.NewRequest(http.MethodPost, ownChangesetsPath, http.NoBody).
		WithContext(gateCtxFor(principalCtx("P1"), t, f.d))
	rec := httptest.NewRecorder()
	f.app.changesets.handleV1Changesets(rec, req)
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

func TestChangesetAPI_AbsentWithoutStore(t *testing.T) {
	var h *changesetsHandler
	rec := httptest.NewRecorder()
	h.handleV1Changesets(rec, httptest.NewRequest(http.MethodGet, ownChangesetsPath, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// TestChangesetAPI_NoHiddenKeys walks the JSON of both routes: a version, a
// claim, a value or a key of the proposer would tell the caller about hidden
// values or other clients.
func TestChangesetAPI_NoHiddenKeys(t *testing.T) {
	f := newChangesetFixture(t, 1)
	id := f.propose(t, "P1", 1, proposalstest.PatchOp("TKT-0001"))
	for _, path := range []string{ownChangesetsPath, ownChangesetsPath + "/" + id} {
		rec := f.get(t, "P1", path, writemode.Live)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var doc any
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &doc))
		for _, key := range allJSONKeys(doc) {
			assert.NotContains(t, []string{
				"version", "base_version", "claim_hash", "claim_until", "proposer_user", "user_key", "identity",
				"values", "base", "proposed", "warnings", "resolved",
			}, key, path)
		}
	}
}

func allJSONKeys(v any) []string {
	var out []string
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			out = append(out, k)
			out = append(out, allJSONKeys(child)...)
		}
	case []any:
		for _, child := range x {
			out = append(out, allJSONKeys(child)...)
		}
	}
	return out
}

// TestChangesetAPI_ListBudget pins that a list page costs the same calls
// whatever the caller has stored.
func TestChangesetAPI_ListBudget(t *testing.T) {
	measure := func(n int) (stored, entities int) {
		f := newChangesetFixture(t, 1)
		for i := range n {
			f.propose(t, "P1", i+1, proposalstest.PatchOp(fmt.Sprintf("TKT-%04d", i+1)))
		}
		f.kept.calls = 0
		rec := f.get(t, "P1", ownChangesetsPath, writemode.Live)
		require.Equal(t, http.StatusOK, rec.Code)
		return f.kept.calls, f.ctr()
	}
	smallStored, smallEntities := measure(10)
	largeStored, largeEntities := measure(50)
	assert.Equal(t, smallStored, largeStored)
	assert.Equal(t, smallEntities, largeEntities)
	assert.Equal(t, 1, largeStored)
}

// TestChangesetAPI_ToolIsMCP pins that the proposer routes read as the MCP
// client, whose changesets they show, and that no other route does.
func TestChangesetAPI_ToolIsMCP(t *testing.T) {
	for path, want := range map[string]string{
		ownChangesetsPath:                principal.ToolMCP,
		ownChangesetsPath + "/CS-AAAAAA": principal.ToolMCP,
		ownChangesetsPath + "-other":     principal.ToolDataEntry,
		changesetsPath:                   principal.ToolDataEntry,
	} {
		assert.Equal(t, want, toolForPath(path), path)
	}
}

// countedResolver counts the header batches of the describe route.
type countedResolver struct {
	changesetResolver
	batches int
}

func (c *countedResolver) ResolveHeadersErr(
	ctx context.Context, w visibility.World, refs []entity.Ref,
) (map[entity.Ref]visibility.ResolvedHeader, error) {
	c.batches++
	return c.changesetResolver.ResolveHeadersErr(ctx, w, refs)
}

// TestChangesetAPI_DescribeBudget pins that showing a changeset resolves its
// targets in one batch, whatever the number of ops.
func TestChangesetAPI_DescribeBudget(t *testing.T) {
	measure := func(n int) (batches, entities int) {
		f := newChangesetFixture(t, n)
		ops := make([]proposals.Op, n)
		for i := range ops {
			ops[i] = proposalstest.PatchOp(fmt.Sprintf("TKT-%04d", i+1))
		}
		id := f.propose(t, "P1", 1, ops...)
		counted := &countedResolver{changesetResolver: f.app.changesets.resolver}
		f.app.changesets.resolver = counted
		before := f.ctr()
		rec := f.get(t, "P1", ownChangesetsPath+"/"+id, writemode.Live)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return counted.batches, f.ctr() - before
	}
	oneBatches, oneEntities := measure(1)
	manyBatches, manyEntities := measure(50)
	assert.Equal(t, 1, oneBatches)
	assert.Equal(t, 1, manyBatches)
	assert.Equal(t, oneEntities, manyEntities)
}
