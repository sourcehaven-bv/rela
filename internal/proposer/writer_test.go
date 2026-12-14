package proposer_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

func TestNew_RejectsNil(t *testing.T) {
	t.Parallel()
	full := newFixture(t).deps
	for name, clear := range map[string]func(d *proposer.Deps){
		"Planner": func(d *proposer.Deps) { d.Planner = nil },
		"Store":   func(d *proposer.Deps) { d.Store = nil },
		"IDs":     func(d *proposer.Deps) { d.IDs = nil },
		"Audit":   func(d *proposer.Deps) { d.Audit = nil },
		"Limiter": func(d *proposer.Deps) { d.Limiter = nil },
		"Clock":   func(d *proposer.Deps) { d.Clock = nil },
	} {
		d := full
		clear(&d)
		_, err := proposer.New(d)
		require.ErrorContains(t, err, name)
	}
}

// TestWriter_RoundTrip proposes every kind of change and checks the stored
// changeset, the receipts, the results and that the graph did not change.
func TestWriter_RoundTrip(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, call := f.open(t)

	made := ticket("New")
	made.Content = "new body"
	created, err := f.w.CreateEntity(ctx, made, entity.CreateOptions{WriteExternalRefs: true})
	require.NoError(t, err)
	assert.Equal(t, &entity.Entity{
		ID: "T-003", Type: "ticket", Properties: map[string]any{"title": "New"}, Content: "new body",
	}, created.Entity)

	updated, err := f.w.PatchEntity(ctx, "T-1", entity.Patch{
		Properties: map[string]any{"title": "x", "points": 4}, MetaUnset: []string{"points"},
	})
	require.NoError(t, err)
	assert.Equal(t, &entity.Entity{ID: "T-1", Type: "ticket", Properties: map[string]any{"title": "x"}}, updated.Entity,
		"the result has only what the caller gave, and a removal wins")

	_, err = f.w.PatchEntity(ctx, "P-1@draft", setTitle("d"))
	require.NoError(t, err)
	body := "because"
	rel, err := f.w.CreateRelation(ctx, entity.RelationKey{From: "T-003", Type: "depends-on", To: "T-2"},
		entity.RelationOptions{Properties: map[string]any{"why": "w"}, Content: &body})
	require.NoError(t, err)
	assert.Equal(t, &entity.Relation{
		From: "T-003", Type: "depends-on", To: "T-2", Properties: map[string]any{"why": "w"}, Content: "because",
	}, rel)
	require.NoError(t, f.w.DeleteRelation(ctx, entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"}))
	gone, err := f.w.DeleteEntityFace(ctx, "P-2", "published", false)
	require.NoError(t, err)
	require.Len(t, gone.DeletedEntities, 1)
	assert.Equal(t, entity.Ref{ID: "P-2", Face: "published"}, gone.DeletedEntities[0].Ref())

	cs := f.stored(t, s.Changeset())
	assert.Equal(t, "alice", cs.Proposer.User)
	assert.Equal(t, proposals.StatusOpen, cs.Status)
	assert.Equal(t, t0.Add(proposer.OpenLifetime), cs.Expires)
	require.Len(t, cs.Ops, 6)
	assert.True(t, cs.Ops[0].Generated)
	assert.JSONEq(t, `"stored title"`, string(cs.Ops[1].Values[0].Base), "the reviewer sees the old value")
	assert.True(t, cs.Ops[1].Values[1].Unset)
	assert.Equal(t, "because", cs.Ops[3].Body.Proposed)
	assert.NotEmpty(t, cs.Ops[5].BaseVersion)

	receipts := call.Receipts()
	require.Len(t, receipts, 6)
	for i, r := range receipts {
		assert.Equal(t, s.Changeset(), r.Changeset)
		assert.Equal(t, i+1, r.Op)
	}
	assert.Equal(t, "P-1@draft", receipts[2].Target)
	assert.Equal(t, "page", receipts[2].Type)
	assert.Equal(t, "T-003 depends-on T-2", receipts[3].Target)
	assert.Len(t, receipts[5].Warnings, 1)

	_, err = f.st.GetEntity(context.Background(), entity.Ref{ID: "T-003"})
	require.ErrorIs(t, err, store.ErrNotFound)
	have, err := f.st.GetEntity(context.Background(), entity.Ref{ID: "T-1"})
	require.NoError(t, err)
	assert.Equal(t, "stored title", have.Properties["title"])
	assert.Empty(t, f.aud.Records())
}

func TestWriter_RefusesWhatItCannotCarry(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, call := f.open(t)
	key := entity.RelationKey{From: "T-2", Type: "depends-on", To: "T-1"}
	create := func(opts entity.CreateOptions) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := f.w.CreateEntity(ctx, ticket("x"), opts)
			return err
		}
	}
	patch := func(id string, p entity.Patch) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := f.w.PatchEntity(ctx, id, p)
			return err
		}
	}
	relate := func(opts entity.RelationOptions) func(context.Context) error {
		return func(ctx context.Context) error {
			_, err := f.w.CreateRelation(ctx, key, opts)
			return err
		}
	}
	huge := strings.Repeat("x", proposals.MaxValueBytes+1)
	hugeBody := strings.Repeat("x", proposals.MaxTextBytes+1)
	many := map[string]any{}
	for i := range proposals.MaxValues + 1 {
		many[fmt.Sprintf("p%d", i)] = 1
	}
	for name, do := range map[string]func(context.Context) error{
		"update": func(ctx context.Context) error { _, err := f.w.UpdateEntity(ctx, ticket("x")); return err },
		"rename": func(ctx context.Context) error {
			_, err := f.w.RenameEntity(ctx, "T-1", "T-9", entity.RenameOptions{})
			return err
		},
		"prefix":           create(entity.CreateOptions{Prefix: "T-"}),
		"variant":          create(entity.CreateOptions{Variant: "v"}),
		"skip automation":  create(entity.CreateOptions{SkipAutomation: true}),
		"id with a face":   create(entity.CreateOptions{ID: "T@x"}),
		"expected version": patch("T-1", entity.Patch{Properties: map[string]any{"title": "x"}, ExpectedVersion: "v"}),
		"empty patch":      patch("T-1", entity.Patch{}),
		"bad address":      patch("T-1@", setTitle("x")),
		"huge value":       patch("T-1", setTitle(huge)),
		"huge body":        patch("T-1", entity.Patch{Content: &hugeBody}),
		"many values":      patch("T-1", entity.Patch{Properties: many}),
		"no JSON":          patch("T-1", entity.Patch{Properties: map[string]any{"title": func() {}}}),
		"huge rows": patch("T-1", entity.Patch{Rows: map[string][]entity.RowOp{
			"steps": {{Op: entity.RowInsert, Values: map[string]any{"text": huge}}},
		}}),
		"NUL":           patch("T-1", setTitle("a\x00b")),
		"list position": relate(entity.RelationOptions{Position: &entity.OrderPosition{Step: 1}}),
		"edge version":  relate(entity.RelationOptions{ExpectedVersion: "v"}),
		"edge unset":    relate(entity.RelationOptions{MetaUnset: []string{"why"}}),
		"id too long":   patch(strings.Repeat("T", 600), setTitle("x")),
	} {
		before := len(f.denied())
		err := do(ctx)
		var refused *proposer.RefusedError
		require.ErrorAs(t, err, &refused, name)
		assert.NotContains(t, err.Error(), "stored", name)
		assert.NotContains(t, err.Error(), "proposer:", name)
		got := f.denied()
		require.Len(t, got, before+1, "%s is in the audit log", name)
		assert.Contains(t, got[before].Summary, "attempted propose:")
		assert.NotContains(t, got[before].Summary, "xxx")
	}

	tags, err := entitymanager.NewVersionTags(f.mgr, nil, nil)
	require.NoError(t, err)
	tagged, _ := tags.WriteAsSeen(ctx, "v1", nil)
	require.ErrorContains(t, patch("T-1", setTitle("x"))(tagged), "version")

	assert.Empty(t, call.Receipts())
	assert.Empty(t, s.Created("T-003"))
	f.requireNone(t)
}

// TestWriter_PlanErrors: the caller gets the error of an ordinary write, and
// the audit log names the rule but no value.
func TestWriter_PlanErrors(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, _, _ := f.open(t)

	_, err := f.w.PatchEntity(ctx, "T-99", setTitle("my value"))
	var missing lua404
	require.ErrorAs(t, err, &missing)
	require.True(t, missing.EntityNotFound())
	_, err = f.w.PatchEntity(ctx, "V-1", setTitle("my value"))
	require.ErrorAs(t, err, &missing, "a hidden entity is a missing one")

	_, err = f.w.CreateEntity(ctx, &entity.Entity{Type: "vault", Properties: map[string]any{"title": "my value"}},
		entity.CreateOptions{ID: "V-2"})
	require.ErrorIs(t, err, acl.ErrForbidden)
	_, err = f.w.PatchEntity(ctx, "T-1", entity.Patch{
		Properties: map[string]any{"ref": "my value"}, WriteExternalRefs: true,
	})
	require.Error(t, err, "the permission to write external references is ignored")

	got := f.denied()
	require.Len(t, got, 4)
	for _, r := range got {
		assert.Equal(t, "alice", r.Principal.User)
		assert.Contains(t, r.Summary, "proposal refused")
		assert.NotContains(t, r.Summary, "my value")
		assert.Nil(t, r.ProposedBy, "only an accepted write names its proposal")
	}
	assert.Contains(t, got[0].Summary, "rule_id=not-found")
	assert.Equal(t, "T-99", got[0].Subject.ID)
	assert.Contains(t, got[2].Summary, "rule_kind=role-grant")
	f.requireNone(t)
}

// lua404 is what the Lua binding looks for in an error.
type lua404 interface{ EntityNotFound() bool }

func TestWriter_DeleteWithoutCascade(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, _, call := f.open(t)
	_, err := f.w.DeleteEntity(ctx, "T-1", false)
	require.ErrorIs(t, err, entity.ErrHasRelations)
	assert.Empty(t, call.Receipts())
	f.requireNone(t)
	require.Len(t, f.denied(), 1)
	assert.Contains(t, f.denied()[0].Summary, "has-relations")

	got, err := f.w.DeleteEntity(ctx, "T-1", true)
	require.NoError(t, err)
	require.Len(t, got.DeletedEntities, 1)
	assert.Empty(t, got.DeletedEntities[0].Properties)
	assert.Len(t, call.Receipts(), 1)
}

// TestWriter_OnlyTheSessionOwner: a session on the ctx of someone else, or of
// the same user with other rights, takes nothing.
func TestWriter_OnlyTheSessionOwner(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.NoError(t, err)

	mcpTool := func(user string) principal.Principal { return principal.Principal{User: user, Tool: principal.ToolMCP} }
	for name, p := range map[string]principal.Principal{
		"another user": mcpTool("bob"),
		"another type": principal.VerifiedFrom("alice", principal.ToolMCP, principal.Claims{PrincipalType: "agent"}),
		"other scopes": principal.VerifiedFrom("alice", principal.ToolMCP, principal.Claims{Scopes: []string{"rela.read"}}),
	} {
		other := f.as(t, p)
		onSession, call := proposer.WithSession(other, s)
		_, err = f.w.PatchEntity(onSession, "T-1", setTitle("y"))
		require.ErrorIs(t, err, proposer.ErrNoSession, name)
		assert.Empty(t, call.Receipts())
		_, err = f.w.OpenChangeset(other, source, s.Changeset())
		require.ErrorIs(t, err, proposals.ErrNotFound, name)
		_, _, err = f.w.Describe(other, f.rows(t, policyYAML), source, s.Changeset())
		require.ErrorIs(t, err, proposals.ErrNotFound, name)
		_, err = f.w.Submit(other, source, s.Changeset())
		require.ErrorIs(t, err, proposals.ErrNotFound, name)
		require.ErrorIs(t, f.w.Withdraw(other, source, s.Changeset()), proposals.ErrNotFound, name)
		list, _, listErr := f.w.List(other, source, "")
		require.NoError(t, listErr)
		assert.Empty(t, list, name)
	}
	assert.Len(t, f.stored(t, s.Changeset()).Ops, 1)

	_, err = f.w.PatchEntity(f.alice(t), "T-1", setTitle("x"))
	require.ErrorIs(t, err, proposer.ErrNoSession, "no session on ctx")
	nobody, _ := proposer.WithSession(context.Background(), s)
	_, err = f.w.PatchEntity(nobody, "T-1", setTitle("x"))
	require.ErrorIs(t, err, proposer.ErrNoPrincipal)
	_, err = f.w.OpenChangeset(context.Background(), source, "")
	require.ErrorIs(t, err, proposer.ErrNoPrincipal)
	_, err = f.w.OpenRun(context.Background(), source, proposer.RunChangesetID("r"))
	require.ErrorIs(t, err, proposer.ErrNoPrincipal)
}

// TestWriter_ForeignExpiredAndMissingAnswerTheSame compares the full texts.
func TestWriter_ForeignExpiredAndMissingAnswerTheSame(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.NoError(t, err)
	bob := f.as(t, principal.Principal{User: "bob", Tool: principal.ToolMCP})
	texts := map[string]bool{}
	open := func(ctx context.Context, id string) {
		_, err := f.w.OpenChangeset(ctx, source, id)
		require.Error(t, err)
		texts[err.Error()] = true
	}
	open(bob, s.Changeset())
	open(ctx, "CS-NOSUCHID")
	open(ctx, "not an id")
	f.clock.pass(proposer.OpenLifetime)
	open(ctx, s.Changeset())
	assert.Len(t, texts, 1)
}

// TestWriter_PlansAgain: a session that another request got ahead of plans
// against what is there now.
func TestWriter_PlansAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, call := f.open(t)
	_, err := f.w.CreateEntity(ctx, ticket("a"), entity.CreateOptions{})
	require.NoError(t, err)
	s2, err := f.w.OpenChangeset(ctx, source, s.Changeset())
	require.NoError(t, err)
	ctx2, _ := proposer.WithSession(ctx, s2)
	_, err = f.w.PatchEntity(ctx2, "T-003", entity.Patch{Properties: map[string]any{"points": 7}})
	require.NoError(t, err)

	got, err := f.w.CreateEntity(ctx, ticket("b"), entity.CreateOptions{})
	require.NoError(t, err)
	assert.Equal(t, "T-004", got.Entity.ID)
	assert.Equal(t, 3, call.Receipts()[1].Op)
	rows := s.Created("T-003")
	require.Len(t, rows, 1)
	assert.Equal(t, map[string]any{"title": "a", "points": 7}, rows[0].Properties, "a whole number stays an int")

	f.props.set(func(h *hooked) { h.onAppend = func() error { return proposals.ErrChanged } })
	_, err = f.w.CreateEntity(ctx, ticket("c"), entity.CreateOptions{})
	require.ErrorIs(t, err, proposals.ErrChanged, "it gives up after a few attempts")
	assert.Len(t, f.stored(t, s.Changeset()).Ops, 3)
}

// takeID makes a live create take the next id, n times, right after an append.
func (f *fixture) takeID(t *testing.T, n int) {
	t.Helper()
	next := 3
	f.props.set(func(h *hooked) {
		h.afterAppend = func() {
			if next >= 3+n {
				return
			}
			require.NoError(t, f.st.CreateEntity(context.Background(), &entity.Entity{
				ID: fmt.Sprintf("T-%03d", next), Type: "ticket", Properties: map[string]any{"title": "live"},
			}))
			next++
		}
	})
}

func TestWriter_TakenID(t *testing.T) {
	t.Parallel()
	t.Run("plans again", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, call := f.open(t)
		f.takeID(t, 2)
		got, err := f.w.CreateEntity(ctx, ticket("a"), entity.CreateOptions{})
		require.NoError(t, err)
		assert.Equal(t, "T-005", got.Entity.ID)
		cs := f.stored(t, s.Changeset())
		require.Len(t, cs.Ops, 1, "the ops with a taken id are gone")
		assert.Equal(t, "T-005", cs.Ops[0].Target.ID)
		assert.Equal(t, 3, call.Receipts()[0].Op)
		assert.Empty(t, s.Created("T-003"))
		assert.Len(t, s.Created("T-005"), 1)
	})
	t.Run("gives up", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, call := f.open(t)
		f.takeID(t, 3)
		_, err := f.w.CreateEntity(ctx, ticket("a"), entity.CreateOptions{})
		require.ErrorIs(t, err, proposals.ErrIDTaken)
		assert.Empty(t, call.Receipts())
		f.requireNone(t)
		_, err = f.w.CreateEntity(ctx, ticket("a"), entity.CreateOptions{})
		require.NoError(t, err, "the session goes on")
		assert.Len(t, f.stored(t, s.Changeset()).Ops, 1)
	})
	t.Run("a later op keeps it", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, s, call := f.open(t)
		f.takeID(t, 1)
		f.props.set(func(h *hooked) { h.onRemove = func() error { return proposals.ErrChanged } })
		_, err := f.w.CreateEntity(ctx, ticket("a"), entity.CreateOptions{})
		require.ErrorContains(t, err, "cannot be accepted")
		assert.Empty(t, call.Receipts())
		assert.Len(t, f.stored(t, s.Changeset()).Ops, 1, "it stays, and is not proposed twice")
	})
	t.Run("a custom id is not checked again", func(t *testing.T) {
		t.Parallel()
		f := newFixture(t)
		ctx, _, _ := f.open(t)
		_, err := f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "x"}},
			entity.CreateOptions{ID: "P-7", Face: "draft"})
		require.NoError(t, err)
		_, err = f.w.CreateEntity(ctx, &entity.Entity{Type: "page", Properties: map[string]any{"title": "y"}},
			entity.CreateOptions{ID: "P-7", Face: "published"})
		require.NoError(t, err)
	})
}

// TestWriter_StoreFails: the caller learns that it failed but not why, and an
// empty changeset does not stay behind.
func TestWriter_StoreFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, _, call := f.open(t)
	secret := errors.New("dial db.internal:5432")
	f.props.set(func(h *hooked) { h.onAppend = func() error { return secret } })
	_, err := f.w.PatchEntity(ctx, "T-1", setTitle("x"))
	require.ErrorIs(t, err, secret)
	assert.NotContains(t, err.Error(), "db.internal")
	assert.Empty(t, call.Receipts())
	f.requireNone(t)
}

func TestWriter_Caps(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx := f.alice(t)
	var last *proposer.Session
	for range proposals.MaxOpenPerSource {
		s, err := f.w.OpenChangeset(ctx, source, "")
		require.NoError(t, err)
		on, _ := proposer.WithSession(ctx, s)
		_, err = f.w.PatchEntity(on, "T-1", setTitle("x"))
		require.NoError(t, err)
		last = s
	}
	on, _, _ := f.open(t)
	_, err := f.w.PatchEntity(on, "T-1", setTitle("x"))
	require.ErrorIs(t, err, proposals.ErrLimit)
	assert.Contains(t, err.Error(), "review")
	before := len(f.denied())
	_, err = f.w.OpenRun(ctx, source, proposer.RunChangesetID("r"))
	require.ErrorIs(t, err, proposals.ErrLimit)
	require.Len(t, f.denied(), before+1)
	assert.Contains(t, f.denied()[before].Summary, "rule_id=limit) attempted propose:run")
	require.NoError(t, f.w.Withdraw(ctx, source, last.Changeset()))
	_, err = f.w.PatchEntity(on, "T-1", setTitle("x"))
	require.NoError(t, err)

	f.clock.pass(time.Hour)
	for range proposals.MaxOps - 1 {
		_, err = f.w.PatchEntity(on, "T-1", setTitle("x"))
		require.NoError(t, err)
	}
	_, err = f.w.PatchEntity(on, "T-1", setTitle("x"))
	require.ErrorIs(t, err, proposals.ErrLimit)
	assert.Contains(t, err.Error(), "full")
}

func TestWriter_RateLimit(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, _, _ := f.open(t)
	ask := func() error { _, err := f.w.PatchEntity(ctx, "V-1", setTitle("x")); return err }
	for range 300 {
		require.NotContains(t, ask().Error(), "too many")
	}
	before := len(f.denied())
	for range 5 {
		require.ErrorContains(t, ask(), "too many")
	}
	require.Len(t, f.denied(), before+1, "recorded once")
	assert.Contains(t, f.denied()[before].Summary, "rate-limit")
	f.clock.pass(time.Second)
	for range 5 {
		require.NotContains(t, ask().Error(), "too many")
	}
	require.ErrorContains(t, ask(), "too many")

	bob := f.as(t, principal.Principal{User: "bob", Tool: principal.ToolMCP})
	s, err := f.w.OpenChangeset(bob, source, "")
	require.NoError(t, err)
	bob, _ = proposer.WithSession(bob, s)
	_, err = f.w.PatchEntity(bob, "T-1", setTitle("x"))
	require.NoError(t, err, "each identity has its own room")
}

// TestWriter_ConcurrentSessions: requests that fill one changeset at the same
// time lose nothing, and every receipt names its own op.
func TestWriter_ConcurrentSessions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, s, _ := f.open(t)
	_, err := f.w.CreateEntity(ctx, ticket("first"), entity.CreateOptions{})
	require.NoError(t, err)
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[int]string{}
	for i := range 8 {
		wg.Go(func() {
			on := s
			if i%2 == 0 {
				var err error
				if on, err = f.w.OpenChangeset(ctx, source, s.Changeset()); err != nil {
					t.Errorf("open: %v", err)
					return
				}
			}
			mine, call := proposer.WithSession(ctx, on)
			got, err := f.w.CreateEntity(mine, ticket(strconv.Itoa(i)), entity.CreateOptions{})
			_ = on.Created("T-003")
			if err != nil {
				if !errors.Is(err, proposals.ErrChanged) {
					t.Errorf("create: %v", err)
				}
				return
			}
			mu.Lock()
			defer mu.Unlock()
			seen[call.Receipts()[0].Op] = got.Entity.ID
		})
	}
	wg.Wait()
	cs := f.stored(t, s.Changeset())
	assert.Len(t, cs.Ops, len(seen)+1)
	ids := map[string]bool{}
	for _, op := range cs.Ops {
		ids[op.Target.ID] = true
		if op.Seq > 1 {
			assert.Equal(t, seen[op.Seq], op.Target.ID)
		}
	}
	assert.Len(t, ids, len(cs.Ops), "no id is given twice")
}

func TestSwitch(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	live := f.mgr
	_, err := proposer.NewSwitch(nil, f.w)
	require.Error(t, err)
	_, err = proposer.NewSwitch(live, nil)
	require.Error(t, err)
	sw, err := proposer.NewSwitch(live, f.w)
	require.NoError(t, err)

	ctx, _, call := f.open(t)
	calls := map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, callErr := sw.CreateEntity(ctx, ticket("x"), entity.CreateOptions{})
			return callErr
		},
		"patch": func(ctx context.Context) error {
			_, callErr := sw.PatchEntity(ctx, "T-1", setTitle("x"))
			return callErr
		},
		"relate": func(ctx context.Context) error {
			_, callErr := sw.CreateRelation(ctx, entity.RelationKey{From: "T-2", Type: "depends-on", To: "T-1"},
				entity.RelationOptions{})
			return callErr
		},
		"unrelate": func(ctx context.Context) error {
			return sw.DeleteRelation(ctx, entity.RelationKey{From: "T-1", Type: "depends-on", To: "T-2"})
		},
		"face": func(ctx context.Context) error {
			_, callErr := sw.DeleteEntityFace(ctx, "P-1", "draft", true)
			return callErr
		},
	}
	for name, do := range calls {
		require.NoError(t, do(ctx), name)
	}
	assert.Len(t, call.Receipts(), len(calls))
	_, err = sw.DeleteEntity(ctx, "T-1", true)
	require.ErrorContains(t, err, "earlier change")
	_, err = sw.UpdateEntity(ctx, ticket("x"))
	require.ErrorContains(t, err, "whole entity")
	_, err = sw.RenameEntity(ctx, "T-1", "T-9", entity.RenameOptions{})
	require.ErrorContains(t, err, "rename")

	have, err := f.st.GetEntity(context.Background(), entity.Ref{ID: "T-1"})
	require.NoError(t, err)
	require.Equal(t, "stored title", have.Properties["title"], "proposing changed nothing")
	liveCtx := f.live(t)
	require.NoError(t, calls["patch"](liveCtx))
	have, err = f.st.GetEntity(context.Background(), entity.Ref{ID: "T-1"})
	require.NoError(t, err)
	require.Equal(t, "x", have.Properties["title"])
}
