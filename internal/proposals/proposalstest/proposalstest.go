// Package proposalstest is the conformance suite every [proposals.Store]
// backend must pass.
package proposalstest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// Factory returns a fresh, empty store for one subtest.
type Factory func(t *testing.T) proposals.Store

// T0 is the instant the suite's fake clock starts at.
var T0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

var (
	agent  = proposals.Proposer{Identity: "system:notes", User: "system:notes", Tool: "scheduler"}
	other  = proposals.Proposer{Identity: "integration:bot", User: "integration:bot", Tool: "mcp"}
	day    = 24 * time.Hour
	token1 = strings.Repeat("a", tokenLen)
	token2 = strings.Repeat("b", tokenLen)
)

const (
	tokenLen   = 32
	weekDays   = 7
	monthDays  = 30
	otherCSNum = 100
)

// RunAll runs every conformance test against stores from newStore.
func RunAll(t *testing.T, newStore Factory) {
	t.Helper()
	tests := map[string]func(*testing.T, Factory){
		"CreateAndGet":               testCreateAndGet,
		"CreateRefusesBadInput":      testCreateRefusesBadInput,
		"CreateRefusesDuplicateID":   testCreateRefusesDuplicateID,
		"OpenCapPerSource":           testOpenCapPerSource,
		"AppendNumbersOps":           testAppendNumbersOps,
		"AppendOnlyByProposer":       testAppendOnlyByProposer,
		"AppendAllOrNone":            testAppendAllOrNone,
		"AppendOpCap":                testAppendOpCap,
		"AppendByteCap":              testAppendByteCap,
		"TransitionTable":            testTransitionTable,
		"ClaimCompleteDerivesStatus": testClaimCompleteDerivesStatus,
		"ClaimIsAllOrNone":           testClaimIsAllOrNone,
		"LapsedClaimReadsPending":    testLapsedClaimReadsPending,
		"ReleaseReturnsToPending":    testReleaseReturnsToPending,
		"RejectDerivesStatus":        testRejectDerivesStatus,
		"EditKeepsBaseAndRecords":    testEditKeepsBaseAndRecords,
		"EditRefusesDecidedOp":       testEditRefusesDecidedOp,
		"ListFiltersAndPages":        testListFiltersAndPages,
		"ExpiredIsGone":              testExpiredIsGone,
		"RenameEntity":               testRenameEntity,
		"MarkStale":                  testMarkStale,
		"PurgeEntity":                testPurgeEntity,
		"RoundTripsValues":           testRoundTripsValues,
		"AppendAfterPurgeNewSeqs":    testAppendAfterPurgeNewSeqs,
		"WithdrawWaitsForClaim":      testWithdrawWaitsForClaim,
		"RejectAndEditNeedTakeover":  testRejectAndEditNeedTakeover,
		"TokenIsNeverStored":         testTokenIsNeverStored,
		"PerIdentityCap":             testPerIdentityCap,
		"WithdrawFreesNoCap":         testWithdrawFreesNoCap,
		"DecisionChecksExpiry":       testDecisionChecksExpiry,
		"StaleFreesNoCap":            testStaleFreesNoCap,
		"ClaimExtendsExpiry":         testClaimExtendsExpiry,
		"RefusesForgedAndNUL":        testRefusesForgedAndNUL,
		"PurgeProposer":              testPurgeProposer,
		"HookInputChecks":            testHookInputChecks,
		"ReservedIDs":                testReservedIDs,
		"ReservationEnds":            testReservationEnds,
	}
	for name, fn := range tests {
		t.Run(name, func(t *testing.T) {
			fn(t, newStore)
		})
	}
}

// RunConcurrency runs the tests that race goroutines on purpose. Backends
// call it from a top-level test named Test*Concurrency, so the race gate
// selects it.
func RunConcurrency(t *testing.T, newStore Factory) {
	t.Helper()
	tests := map[string]func(*testing.T, Factory){
		"ClaimOneWins": testConcurrentClaimOneWins,
		"AppendCap":    testConcurrentAppendCap,
		"CreateCap":    testConcurrentCreateCap,
		"SameID":       testConcurrentSameID,
		"CreateAppend": testConcurrentCreateAppend,
	}
	for name, fn := range tests {
		t.Run(name, func(t *testing.T) {
			fn(t, newStore)
		})
	}
}

// NewChangeset returns a valid new changeset for p with id CS-<n padded>.
func NewChangeset(p proposals.Proposer, n int) proposals.Changeset {
	return proposals.Changeset{
		ID: fmt.Sprintf("CS-%06d", n), Proposer: p, Source: "schedule:notes",
		Model: "small-4b", Note: "from note 7", Expires: T0.Add(weekDays * day),
	}
}

// PatchOp returns a valid patch of title on target.
func PatchOp(target string) proposals.Op {
	return proposals.Op{
		Kind: proposals.OpPatch, Target: faceless(target), Type: "task", BaseVersion: "v1",
		Values: []proposals.Value{{Property: "title", Base: json.RawMessage(`"old"`), Proposed: json.RawMessage(`"new"`)}},
	}
}

// CreateOp returns a valid create op whose id target rela generated.
func CreateOp(target string) proposals.Op {
	return proposals.Op{Kind: proposals.OpCreate, Type: "ticket", Target: faceless(target), Generated: true}
}

// ChosenIDOp is [CreateOp] with an id the proposer chose.
func ChosenIDOp(target string) proposals.Op {
	op := CreateOp(target)
	op.Generated = false
	return op
}

// RelateOp returns a valid relate op from from to to.
func RelateOp(from, to string) proposals.Op {
	return proposals.Op{
		Kind:     proposals.OpRelate,
		Relation: &proposals.Relation{Type: "depends-on", From: faceless(from), To: to},
	}
}

func create(t *testing.T, s proposals.Store, cs proposals.Changeset) proposals.Changeset {
	t.Helper()
	got, err := s.Create(context.Background(), cs, T0)
	require.NoError(t, err)
	return got
}

// openWithOps creates changeset n with ops and leaves it open.
func openWithOps(t *testing.T, s proposals.Store, n int, ops ...proposals.Op) proposals.Changeset {
	t.Helper()
	cs := create(t, s, NewChangeset(agent, n))
	got, err := s.Append(context.Background(), cs.ID, agent, cs.Source, ops, T0)
	require.NoError(t, err)
	return got
}

// withOps creates changeset n with ops and submits it for review.
func withOps(t *testing.T, s proposals.Store, n int, ops ...proposals.Op) proposals.Changeset {
	t.Helper()
	cs := openWithOps(t, s, n, ops...)
	got, err := s.Transition(context.Background(), cs.ID, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, cs.Expires, T0)
	require.NoError(t, err)
	return got
}

func claim(seqs ...int) proposals.Claim {
	return proposals.Claim{Seqs: seqs, By: "alice", Token: token1, Until: T0.Add(time.Minute)}
}

func states(cs proposals.Changeset, now time.Time) []proposals.OpState {
	out := make([]proposals.OpState, len(cs.Ops))
	for i, op := range cs.Ops {
		out[i] = op.EffectiveState(now)
	}
	return out
}

func testCreateAndGet(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	got := create(t, s, NewChangeset(agent, 1))
	assert.Equal(t, proposals.StatusOpen, got.Status)
	assert.Equal(t, T0, got.Created)
	assert.Empty(t, got.Ops)
	read, err := s.Get(ctx, got.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, got.ID, read.ID)
	assert.Equal(t, agent, read.Proposer)
	assert.Equal(t, "from note 7", read.Note)
	assert.Equal(t, T0.Add(weekDays*day), read.Expires)
	_, err = s.Get(ctx, "CS-NOSUCH", T0)
	require.ErrorIs(t, err, proposals.ErrNotFound)
}

func testCreateRefusesBadInput(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cases := map[string]func(*proposals.Changeset){
		"bad id":            func(cs *proposals.Changeset) { cs.ID = "cs-1" },
		"no identity":       func(cs *proposals.Changeset) { cs.Proposer.Identity = "" },
		"no source":         func(cs *proposals.Changeset) { cs.Source = "" },
		"line separator":    func(cs *proposals.Changeset) { cs.Note = "a\u2028b" },
		"next line":         func(cs *proposals.Changeset) { cs.Note = "a\u0085b" },
		"bidi":              func(cs *proposals.Changeset) { cs.Model = "a\u202Eb" },
		"nul":               func(cs *proposals.Changeset) { cs.Source = "a\x00b" },
		"long note":         func(cs *proposals.Changeset) { cs.Note = strings.Repeat("x", proposals.MaxNoteRunes+1) },
		"expired":           func(cs *proposals.Changeset) { cs.Expires = T0 },
		"carries ops":       func(cs *proposals.Changeset) { cs.Ops = []proposals.Op{PatchOp("T-1")} },
		"invalid utf8 note": func(cs *proposals.Changeset) { cs.Note = "\xff" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cs := NewChangeset(agent, 1)
			mutate(&cs)
			_, err := s.Create(ctx, cs, T0)
			require.ErrorIs(t, err, proposals.ErrInvalid)
		})
	}
	list, _, err := s.List(ctx, proposals.Filter{}, proposals.Page{}, T0)
	require.NoError(t, err)
	assert.Empty(t, list)
}

func testCreateRefusesDuplicateID(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	create(t, s, NewChangeset(agent, 1))
	_, err := s.Create(context.Background(), NewChangeset(other, 1), T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
}

func testOpenCapPerSource(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	for i := range proposals.MaxOpenPerSource {
		create(t, s, NewChangeset(agent, i+1))
	}
	_, err := s.Create(ctx, NewChangeset(agent, otherCSNum), T0)
	require.ErrorIs(t, err, proposals.ErrLimit)
	cs := NewChangeset(agent, otherCSNum+1)
	cs.Source = "mcp:other"
	_, err = s.Create(ctx, cs, T0)
	require.NoError(t, err, "the cap is per source")
	_, err = s.Create(ctx, NewChangeset(other, otherCSNum+2), T0)
	require.NoError(t, err, "the cap is per identity")
	_, err = s.Transition(ctx, "CS-000001", []proposals.Status{proposals.StatusOpen},
		proposals.StatusWithdrawn, T0.Add(day), T0)
	require.NoError(t, err)
	_, err = s.Create(ctx, NewChangeset(agent, otherCSNum+3), T0)
	require.NoError(t, err, "a withdrawn changeset frees its slot")
}

func testAppendNumbersOps(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	cs := openWithOps(t, s, 1, PatchOp("T-1"), RelateOp("T-1", "T-2"))
	got, err := s.Append(context.Background(), cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-3")}, T0)
	require.NoError(t, err)
	require.Len(t, got.Ops, 3)
	for i, op := range got.Ops {
		assert.Equal(t, i+1, op.Seq)
		assert.Equal(t, proposals.OpPending, op.State)
	}
}

func testAppendOnlyByProposer(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := create(t, s, NewChangeset(agent, 1))
	_, err := s.Append(ctx, cs.ID, other, cs.Source, []proposals.Op{PatchOp("T-1")}, T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	_, err = s.Append(ctx, cs.ID, agent, "mcp:else", []proposals.Op{PatchOp("T-1")}, T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	_, err = s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-1")}, T0)
	require.NoError(t, err)
	open := []proposals.Status{proposals.StatusOpen}
	_, err = s.Transition(ctx, cs.ID, open, proposals.StatusSubmitted, T0.Add(day), T0)
	require.NoError(t, err)
	_, err = s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-1")}, T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "a submitted changeset takes no more ops")
}

func testAppendAllOrNone(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := create(t, s, NewChangeset(agent, 1))
	bad := PatchOp("T-2")
	bad.Values[0].Proposed = json.RawMessage(`{not json`)
	_, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-1"), bad}, T0)
	require.ErrorIs(t, err, proposals.ErrInvalid)
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Empty(t, got.Ops)
	cases := map[string]proposals.Op{
		"seq set":         func() proposals.Op { o := PatchOp("T-1"); o.Seq = 4; return o }(),
		"unknown kind":    {Kind: "rename", Target: faceless("T-1"), Type: "task"},
		"relate no rel":   {Kind: proposals.OpRelate},
		"faced target":    func() proposals.Op { o := RelateOp("T-1", "T-2@draft"); return o }(),
		"delete values":   func() proposals.Op { o := PatchOp("T-1"); o.Kind = proposals.OpDelete; return o }(),
		"empty patch":     {Kind: proposals.OpPatch, Target: faceless("T-1"), Type: "task"},
		"unset and value": func() proposals.Op { o := PatchOp("T-1"); o.Values[0].Unset = true; return o }(),
		"value too large": func() proposals.Op {
			o := PatchOp("T-1")
			o.Values[0].Proposed = json.RawMessage(`"` + strings.Repeat("x", proposals.MaxValueBytes) + `"`)
			return o
		}(),
	}
	for name, op := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{op}, T0)
			require.ErrorIs(t, err, proposals.ErrInvalid)
		})
	}
}

func testAppendOpCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := create(t, s, NewChangeset(agent, 1))
	ops := make([]proposals.Op, proposals.MaxOps)
	for i := range ops {
		ops[i] = PatchOp(fmt.Sprintf("T-%d", i))
	}
	_, err := s.Append(ctx, cs.ID, agent, cs.Source, ops, T0)
	require.NoError(t, err)
	_, err = s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-X")}, T0)
	require.ErrorIs(t, err, proposals.ErrLimit)
}

func testAppendByteCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := create(t, s, NewChangeset(agent, 1))
	big := strings.Repeat("y", proposals.MaxTextBytes/2)
	bodyOp := func(id string) proposals.Op {
		return proposals.Op{Kind: proposals.OpPatch, Target: faceless(id), Type: "task",
			Body: &proposals.Text{Base: big, Proposed: big}}
	}
	perOp := bodyOp("T-0").Size()
	fit := proposals.MaxChangesetBytes / perOp
	ops := make([]proposals.Op, fit)
	for i := range ops {
		ops[i] = bodyOp(fmt.Sprintf("T-%d", i))
	}
	_, err := s.Append(ctx, cs.ID, agent, cs.Source, ops, T0)
	require.NoError(t, err)
	_, err = s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{bodyOp("T-X")}, T0)
	require.ErrorIs(t, err, proposals.ErrLimit)
}

func testTransitionTable(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	empty := create(t, s, NewChangeset(agent, 2))
	_, err := s.Transition(ctx, empty.ID, []proposals.Status{proposals.StatusOpen}, proposals.StatusSubmitted,
		T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrInvalid, "an empty changeset cannot be submitted")
	_, err = s.Transition(ctx, empty.ID, []proposals.Status{proposals.StatusOpen}, proposals.StatusWithdrawn,
		T0.Add(proposals.MaxLifetime+day), T0)
	require.ErrorIs(t, err, proposals.ErrInvalid, "expiry beyond the maximum lifetime")
	cs := openWithOps(t, s, 1, PatchOp("T-1"))
	_, err = s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "an open changeset takes no decisions")
	_, err = s.RejectOps(ctx, cs.ID, []int{1}, "alice", T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "an open changeset takes no decisions")
	open := []proposals.Status{proposals.StatusOpen}
	for _, to := range []proposals.Status{proposals.StatusAccepted, proposals.StatusRejected, proposals.StatusPartial} {
		_, err = s.Transition(ctx, cs.ID, open, to, T0.Add(day), T0)
		require.ErrorIs(t, err, proposals.ErrConflict, "%s is derived, never set", to)
	}
	_, err = s.Transition(ctx, cs.ID, []proposals.Status{proposals.StatusSubmitted},
		proposals.StatusWithdrawn, T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "the current status must be listed")
	got, err := s.Transition(ctx, cs.ID, open, proposals.StatusSubmitted, T0.Add(3*day), T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusSubmitted, got.Status)
	assert.Equal(t, T0.Add(3*day), got.Expires)
	_, err = s.Transition(ctx, cs.ID, []proposals.Status{proposals.StatusSubmitted},
		proposals.StatusWithdrawn, T0.Add(day), T0)
	require.NoError(t, err)
	_, err = s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "a withdrawn changeset takes no decisions")
}

func testClaimCompleteDerivesStatus(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), PatchOp("T-2"))
	got, err := s.ClaimOps(ctx, cs.ID, claim(1, 2), T0)
	require.NoError(t, err)
	assert.Equal(t, []proposals.OpState{proposals.OpApplying, proposals.OpApplying}, states(got, T0))
	onlyFirst := []proposals.Result{{Seq: 1, State: proposals.OpAccepted}}
	_, err = s.CompleteOps(ctx, cs.ID, token1, onlyFirst, T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrInvalid, "every claimed op needs a result")
	_, err = s.CompleteOps(ctx, cs.ID, token2, onlyFirst, T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "another token")
	got, err = s.CompleteOps(ctx, cs.ID, token1, []proposals.Result{
		{Seq: 1, State: proposals.OpAccepted}, {Seq: 2, State: proposals.OpStale},
	}, T0.Add(monthDays*day), T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusPartial, got.Status)
	assert.Equal(t, T0.Add(monthDays*day), got.Expires)
	assert.Equal(t, "alice", got.Ops[0].DecidedBy)
	assert.Empty(t, got.Ops[0].ClaimHash)
}

func testClaimIsAllOrNone(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), PatchOp("T-2"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	c := claim(1, 2)
	c.Token = token2
	_, err = s.ClaimOps(ctx, cs.ID, c, T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
	c.Seqs = []int{2, 9}
	_, err = s.ClaimOps(ctx, cs.ID, c, T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "an unknown seq")
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, []proposals.OpState{proposals.OpApplying, proposals.OpPending}, states(got, T0))
	bad := claim(2)
	bad.Token = "short"
	_, err = s.ClaimOps(ctx, cs.ID, bad, T0)
	require.ErrorIs(t, err, proposals.ErrInvalid)
}

func testLapsedClaimReadsPending(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	later := T0.Add(time.Minute)
	got, err := s.Get(ctx, cs.ID, later)
	require.NoError(t, err)
	assert.Equal(t, proposals.OpPending, got.Ops[0].EffectiveState(later))
	accepted := []proposals.Result{{Seq: 1, State: proposals.OpAccepted}}
	got, err = s.CompleteOps(ctx, cs.ID, token1, accepted, later.Add(day), later)
	require.NoError(t, err, "a lapsed claim nobody took over still completes")
	assert.Equal(t, proposals.StatusAccepted, got.Status)
	cs2 := withOps(t, s, 2, PatchOp("T-1"))
	_, err = s.ClaimOps(ctx, cs2.ID, claim(1), T0)
	require.NoError(t, err)
	takeover := proposals.Claim{Seqs: []int{1}, By: "bob", Token: token2, Until: later.Add(time.Minute)}
	_, err = s.ClaimOps(ctx, cs2.ID, takeover, later)
	require.NoError(t, err)
	_, err = s.CompleteOps(ctx, cs2.ID, token1, accepted, later.Add(day), later)
	require.ErrorIs(t, err, proposals.ErrConflict, "a taken-over claim cannot complete")
}

func testReleaseReturnsToPending(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	require.NoError(t, s.ReleaseOps(ctx, cs.ID, token1, T0))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.OpPending, got.Ops[0].State)
	assert.Empty(t, got.Ops[0].DecidedBy)
	require.NoError(t, s.ReleaseOps(ctx, cs.ID, token1, T0), "releasing twice is harmless")
}

func testRejectDerivesStatus(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), PatchOp("T-2"))
	got, err := s.RejectOps(ctx, cs.ID, []int{1}, "alice", T0.Add(day), T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusSubmitted, got.Status, "an op is still pending")
	_, err = s.RejectOps(ctx, cs.ID, []int{1, 2}, "alice", T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "op 1 is no longer pending")
	got, err = s.RejectOps(ctx, cs.ID, []int{2}, "alice", T0.Add(day), T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusRejected, got.Status)
	assert.Equal(t, T0.Add(day), got.Expires)
}

func testEditKeepsBaseAndRecords(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	op := PatchOp("T-1")
	op.Body = &proposals.Text{Base: "old body", Proposed: "new body"}
	cs := withOps(t, s, 1, op)
	body := "fixed body"
	got, err := s.EditOp(ctx, cs.ID, 1, []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"fixed"`)}},
		&body, "alice", T0)
	require.NoError(t, err)
	edited := got.Ops[0]
	assert.JSONEq(t, `"old"`, string(edited.Values[0].Base))
	assert.JSONEq(t, `"fixed"`, string(edited.Values[0].Proposed))
	assert.Equal(t, proposals.Text{Base: "old body", Proposed: "fixed body"}, *edited.Body)
	assert.Equal(t, "alice", edited.EditedBy)
	assert.Equal(t, T0, edited.Edited)
	_, err = s.EditOp(ctx, cs.ID, 1, []proposals.Value{{Property: "owner", Proposed: json.RawMessage(`"x"`)}},
		nil, "alice", T0)
	require.ErrorIs(t, err, proposals.ErrInvalid, "an edit cannot add a property")
}

func testEditRefusesDecidedOp(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), PatchOp("T-2"))
	_, err := s.RejectOps(ctx, cs.ID, []int{1}, "alice", T0.Add(day), T0)
	require.NoError(t, err)
	_, err = s.EditOp(ctx, cs.ID, 1, []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"x"`)}},
		nil, "alice", T0)
	require.ErrorIs(t, err, proposals.ErrConflict)
}

func testListFiltersAndPages(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	for i := range 5 {
		cs := NewChangeset(agent, i+1)
		_, err := s.Create(ctx, cs, T0.Add(time.Duration(i)*time.Second))
		require.NoError(t, err)
	}
	_, err := s.Append(ctx, "CS-000002", agent, "schedule:notes", []proposals.Op{RelateOp("T-1", "T-9")}, T0)
	require.NoError(t, err)
	create(t, s, NewChangeset(other, otherCSNum))
	now := T0.Add(time.Minute)
	page, next, err := s.List(ctx, proposals.Filter{Proposer: agent.Identity}, proposals.Page{Limit: 2}, now)
	require.NoError(t, err)
	require.Len(t, page, 2)
	assert.Equal(t, []string{"CS-000005", "CS-000004"}, []string{page[0].ID, page[1].ID})
	require.NotEmpty(t, next)
	var seen []string
	for next != "" {
		mine := proposals.Filter{Proposer: agent.Identity}
		page, next, err = s.List(ctx, mine, proposals.Page{After: next, Limit: 2}, now)
		require.NoError(t, err)
		for _, sum := range page {
			seen = append(seen, sum.ID)
		}
	}
	assert.Equal(t, []string{"CS-000003", "CS-000002", "CS-000001"}, seen)
	byEntity, _, err := s.List(ctx, proposals.Filter{Entity: "T-9"}, proposals.Page{}, now)
	require.NoError(t, err)
	require.Len(t, byEntity, 1)
	assert.Equal(t, "CS-000002", byEntity[0].ID)
	assert.Equal(t, 1, byEntity[0].Counts[proposals.OpPending])
	bySubmitted, _, err := s.List(ctx, proposals.Filter{Statuses: []proposals.Status{proposals.StatusSubmitted}},
		proposals.Page{}, now)
	require.NoError(t, err)
	assert.Empty(t, bySubmitted)
	_, _, err = s.List(ctx, proposals.Filter{}, proposals.Page{After: "!!"}, now)
	require.ErrorIs(t, err, proposals.ErrInvalid)
}

func testExpiredIsGone(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	at := cs.Expires
	_, err := s.Get(ctx, cs.ID, at)
	require.ErrorIs(t, err, proposals.ErrNotFound, "expired exactly at Expires")
	list, _, err := s.List(ctx, proposals.Filter{}, proposals.Page{}, at)
	require.NoError(t, err)
	assert.Empty(t, list)
	again := NewChangeset(agent, 1)
	again.Expires = at.Add(day)
	_, err = s.Create(ctx, again, at)
	require.NoError(t, err, "the expired id was removed by the next write")
}

func testRenameEntity(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	newOne := proposals.Op{Kind: proposals.OpCreate, Target: faceless("T-NEW"), Type: "task",
		Values: []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"n"`)}}}
	cs := withOps(t, s, 1, PatchOp("T-1"), RelateOp("T-2", "T-1"), newOne)
	require.NoError(t, s.RenameEntity(ctx, "T-1", "T-NEW", T0))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, "T-NEW", got.Ops[0].Target.ID)
	assert.Equal(t, "T-NEW", got.Ops[1].Relation.To)
	assert.Equal(t, proposals.OpStale, got.Ops[2].State, "a create on the new id cannot apply")
}

func testMarkStale(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), RelateOp("T-2", "T-1"), PatchOp("T-3"))
	require.NoError(t, s.MarkStale(ctx, "T-1", T0))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, []proposals.OpState{proposals.OpStale, proposals.OpStale, proposals.OpPending}, states(got, T0))
	assert.JSONEq(t, `"new"`, string(got.Ops[0].Values[0].Proposed), "content stays for the reviewer")
	require.NoError(t, s.MarkStale(ctx, "T-3", T0))
	got, err = s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusStale, got.Status, "nothing is left to accept")
}

func testPurgeEntity(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), RelateOp("T-2", "T-1"), PatchOp("T-3"))
	require.NoError(t, s.PurgeEntity(ctx, "T-1", T0))
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	require.Len(t, got.Ops, 1)
	assert.Equal(t, 3, got.Ops[0].Seq, "seqs of the remaining ops are kept")
	byEntity, _, err := s.List(ctx, proposals.Filter{Entity: "T-1"}, proposals.Page{}, T0)
	require.NoError(t, err)
	assert.Empty(t, byEntity)
}

func testConcurrentClaimOneWins(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	const n = 20
	var wins, conflicts int
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			c := proposals.Claim{Seqs: []int{1}, By: "r", Token: fmt.Sprintf("%032d", i), Until: T0.Add(time.Minute)}
			_, err := s.ClaimOps(ctx, cs.ID, c, T0)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, proposals.ErrConflict):
				conflicts++
			default:
				t.Errorf("claim: %v", err)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, 1, wins)
	assert.Equal(t, n-1, conflicts)
}

func testConcurrentAppendCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := create(t, s, NewChangeset(agent, 1))
	const batch = 15
	var wg sync.WaitGroup
	for g := range 20 {
		wg.Go(func() {
			ops := make([]proposals.Op, batch)
			for i := range ops {
				ops[i] = PatchOp(fmt.Sprintf("T-%d-%d", g, i))
			}
			_, err := s.Append(ctx, cs.ID, agent, cs.Source, ops, T0)
			if err != nil && !errors.Is(err, proposals.ErrLimit) {
				t.Errorf("append: %v", err)
			}
		})
	}
	wg.Wait()
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Len(t, got.Ops, (proposals.MaxOps/batch)*batch)
	for i, op := range got.Ops {
		assert.Equal(t, i+1, op.Seq, "seqs stay dense under concurrency")
	}
}

func testConcurrentCreateCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	var mu sync.Mutex
	made := 0
	for i := range proposals.MaxOpenPerSource + 10 {
		wg.Go(func() {
			_, err := s.Create(ctx, NewChangeset(agent, i+1), T0)
			if err != nil && !errors.Is(err, proposals.ErrLimit) {
				t.Errorf("create: %v", err)
			}
			if err == nil {
				mu.Lock()
				made++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	assert.Equal(t, proposals.MaxOpenPerSource, made)
}

func testRoundTripsValues(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	op := proposals.Op{
		Kind: proposals.OpPatch, Target: entity.Ref{ID: "P-1", Face: mustFace(t, "draft")}, Type: "policy",
		BaseVersion: "abc", Warnings: []string{"title is long"},
		Values: []proposals.Value{
			{Property: "owner", Base: json.RawMessage(`"x"`), Unset: true},
			{Property: "tags", Proposed: json.RawMessage(`{"z": 1,  "a":[ "b" ]}`)},
		},
	}
	rel := RelateOp("P-1", "C-1")
	rel.Relation.From = entity.Ref{ID: "P-1", Face: mustFace(t, "draft")}
	rel.Relation.Values = []proposals.Value{{Property: "weight", Proposed: json.RawMessage(`3`)}}
	cs := withOps(t, s, 1, op, rel)
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	require.Len(t, got.Ops, 2)
	assert.Equal(t, op.Target, got.Ops[0].Target)
	assert.True(t, got.Ops[0].Values[0].Unset)
	stored := got.Ops[0].Values[1].Proposed
	assert.Len(t, stored, len(`{"z":1,"a":["b"]}`), "compacted")
	assert.Less(t, bytes.Index(stored, []byte(`"z"`)), bytes.Index(stored, []byte(`"a"`)), "key order kept")
	assert.Equal(t, []string{"title is long"}, got.Ops[0].Warnings)
	assert.Equal(t, "abc", got.Ops[0].BaseVersion)
	assert.Equal(t, rel.Relation.From, got.Ops[1].Relation.From)
	assert.JSONEq(t, `3`, string(got.Ops[1].Relation.Values[0].Proposed))
}

func mustFace(t *testing.T, name string) entity.Face {
	t.Helper()
	f, err := entity.ParseFace(name)
	require.NoError(t, err)
	return f
}

func testAppendAfterPurgeNewSeqs(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := openWithOps(t, s, 1, PatchOp("T-1"), PatchOp("T-2"), PatchOp("T-3"))
	require.NoError(t, s.PurgeEntity(ctx, "T-3", T0))
	got, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-4")}, T0)
	require.NoError(t, err)
	seqs := make([]int, len(got.Ops))
	for i, op := range got.Ops {
		seqs[i] = op.Seq
	}
	assert.Equal(t, []int{1, 2, 4}, seqs, "a purged seq is never reused")
}

func testWithdrawWaitsForClaim(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	submitted := []proposals.Status{proposals.StatusSubmitted}
	_, err = s.Transition(ctx, cs.ID, submitted, proposals.StatusWithdrawn, T0.Add(day), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "an apply is running")
	later := T0.Add(time.Minute)
	_, err = s.Transition(ctx, cs.ID, submitted, proposals.StatusWithdrawn, later.Add(day), later)
	require.NoError(t, err, "a lapsed claim does not hold the proposer back")
	got, err := s.CompleteOps(ctx, cs.ID, token1, []proposals.Result{{Seq: 1, State: proposals.OpAccepted}},
		later.Add(day), later)
	require.NoError(t, err, "the late apply is still recorded")
	assert.Equal(t, proposals.OpAccepted, got.Ops[0].State)
	assert.Equal(t, proposals.StatusWithdrawn, got.Status)
}

func testRejectAndEditNeedTakeover(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	later := T0.Add(time.Minute)
	_, err = s.RejectOps(ctx, cs.ID, []int{1}, "bob", later.Add(day), later)
	require.ErrorIs(t, err, proposals.ErrConflict, "a lapsed claim is taken over before a reject")
	_, err = s.EditOp(ctx, cs.ID, 1, []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"x"`)}},
		nil, "bob", later)
	require.ErrorIs(t, err, proposals.ErrConflict, "a lapsed claim is taken over before an edit")
	takeover := proposals.Claim{Seqs: []int{1}, By: "bob", Token: token2, Until: later.Add(time.Minute)}
	_, err = s.ClaimOps(ctx, cs.ID, takeover, later)
	require.NoError(t, err)
	require.NoError(t, s.ReleaseOps(ctx, cs.ID, token2, later))
	_, err = s.EditOp(ctx, cs.ID, 1, []proposals.Value{{Property: "title", Proposed: json.RawMessage(`"x"`)}},
		nil, "bob", later)
	require.NoError(t, err)
	_, err = s.CompleteOps(ctx, cs.ID, token1, []proposals.Result{{Seq: 1, State: proposals.OpAccepted}},
		later.Add(day), later)
	require.ErrorIs(t, err, proposals.ErrConflict, "the first claim no longer completes")
}

func testTokenIsNeverStored(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), token1)
	assert.Equal(t, proposals.HashToken(token1), got.Ops[0].ClaimHash)
	_, err = s.CompleteOps(ctx, cs.ID, got.Ops[0].ClaimHash, []proposals.Result{{Seq: 1, State: proposals.OpAccepted}},
		T0.Add(day), T0)
	require.Error(t, err, "the stored hash does not complete the claim")
	tooLong := claim(1)
	tooLong.Token = token2
	tooLong.Until = T0.Add(proposals.MaxClaim + time.Second)
	_, err = s.ClaimOps(ctx, cs.ID, tooLong, T0)
	require.ErrorIs(t, err, proposals.ErrInvalid)
}

func testPerIdentityCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	for i := range proposals.MaxOpenPerIdentity {
		cs := NewChangeset(agent, i+1)
		cs.Source = fmt.Sprintf("source-%d", i)
		_, err := s.Create(ctx, cs, T0)
		require.NoError(t, err)
	}
	cs := NewChangeset(agent, otherCSNum*10)
	cs.Source = "source-new"
	_, err := s.Create(ctx, cs, T0)
	require.ErrorIs(t, err, proposals.ErrLimit, "varying the source does not lift the cap")
}

// testWithdrawFreesNoCap pins that one proposer cannot fill the store by
// creating and withdrawing, and that the room returns when those expire.
func testWithdrawFreesNoCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	open := []proposals.Status{proposals.StatusOpen}
	first := create(t, s, NewChangeset(agent, 1))
	_, err := s.Transition(ctx, first.ID, open, proposals.StatusWithdrawn,
		T0.Add(proposals.MaxUnreviewedLifetime+day), T0)
	require.ErrorIs(t, err, proposals.ErrInvalid, "a withdrawal cannot keep content for long")
	for i := range proposals.MaxOpenPerIdentity {
		id := first.ID
		if i > 0 {
			id = create(t, s, NewChangeset(agent, i+1)).ID
		}
		_, err = s.Transition(ctx, id, open, proposals.StatusWithdrawn, T0.Add(day), T0)
		require.NoError(t, err)
	}
	next := NewChangeset(agent, proposals.MaxOpenPerIdentity+1)
	_, err = s.Create(ctx, next, T0)
	require.ErrorIs(t, err, proposals.ErrLimit)
	create(t, s, NewChangeset(other, proposals.MaxOpenPerIdentity+2))
	later := T0.Add(day)
	next.Expires = later.Add(day)
	_, err = s.Create(ctx, next, later)
	require.NoError(t, err, "expired withdrawals no longer count")
}

func testDecisionChecksExpiry(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"), PatchOp("T-2"))
	_, err := s.ClaimOps(ctx, cs.ID, claim(1), T0)
	require.NoError(t, err)
	accepted := []proposals.Result{{Seq: 1, State: proposals.OpAccepted}}
	for name, expires := range map[string]time.Time{
		"zero": {}, "past": T0, "too far": T0.Add(proposals.MaxLifetime + day),
	} {
		_, err = s.RejectOps(ctx, cs.ID, []int{2}, "alice", expires, T0)
		require.ErrorIs(t, err, proposals.ErrInvalid, "reject with expiry %s", name)
	}
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Equal(t, cs.Expires, got.Expires)
	assert.Equal(t, proposals.StatusSubmitted, got.Status)
	_, err = s.CompleteOps(ctx, cs.ID, token1, accepted, time.Time{}, T0)
	require.NoError(t, err, "the apply happened, so its result is recorded")
	second := claim(2)
	second.Token = token2
	_, err = s.ClaimOps(ctx, cs.ID, second, T0)
	require.NoError(t, err)
	got, err = s.CompleteOps(ctx, cs.ID, token2, []proposals.Result{{Seq: 2, State: proposals.OpAccepted}},
		T0.Add(proposals.MaxLifetime+day), T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusAccepted, got.Status)
	assert.Equal(t, T0.Add(proposals.MaxLifetime), got.Expires, "cut to the maximum lifetime")

	last := withOps(t, s, 2, PatchOp("T-3"))
	_, err = s.ClaimOps(ctx, last.ID, claim(1), T0)
	require.NoError(t, err)
	got, err = s.CompleteOps(ctx, last.ID, token1, accepted, time.Time{}, T0)
	require.NoError(t, err)
	assert.Equal(t, last.Expires, got.Expires, "an unusable expiry leaves the current one")
}

// testStaleFreesNoCap pins that deleting the target of an own proposal does
// not free room: no reviewer decided it.
func testStaleFreesNoCap(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	for i := range proposals.MaxOpenPerIdentity {
		cs := NewChangeset(agent, i+1)
		cs.Source = fmt.Sprintf("source-%d", i)
		cs.Expires = T0.Add(proposals.MaxLifetime)
		cs = create(t, s, cs)
		_, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{PatchOp("T-1")}, T0)
		require.NoError(t, err)
		_, err = s.Transition(ctx, cs.ID, []proposals.Status{proposals.StatusOpen}, proposals.StatusSubmitted,
			cs.Expires, T0)
		require.NoError(t, err)
	}
	require.NoError(t, s.MarkStale(ctx, "T-1", T0))
	got, err := s.Get(ctx, NewChangeset(agent, 1).ID, T0)
	require.NoError(t, err)
	assert.Equal(t, proposals.StatusStale, got.Status)
	assert.Equal(t, T0.Add(proposals.MaxUnreviewedLifetime), got.Expires)
	_, err = s.Create(ctx, NewChangeset(agent, proposals.MaxOpenPerIdentity+1), T0)
	require.ErrorIs(t, err, proposals.ErrLimit)
	_, err = s.Create(ctx, NewChangeset(agent, 1), T0)
	require.ErrorIs(t, err, proposals.ErrConflict, "a taken id is reported before a full cap")
}

func testClaimExtendsExpiry(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := withOps(t, s, 1, PatchOp("T-1"))
	at := cs.Expires.Add(-time.Second)
	c := claim(1)
	c.Until = at.Add(time.Minute)
	got, err := s.ClaimOps(ctx, cs.ID, c, at)
	require.NoError(t, err)
	assert.Equal(t, c.Until, got.Expires)
	during := cs.Expires.Add(time.Second)
	_, err = s.CompleteOps(ctx, cs.ID, token1, []proposals.Result{{Seq: 1, State: proposals.OpAccepted}},
		during.Add(day), during)
	require.NoError(t, err, "the changeset outlives the claim that applies it")
}

func testRefusesForgedAndNUL(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	cs := create(t, s, NewChangeset(agent, 1))
	cases := map[string]proposals.Op{
		"decided time": func() proposals.Op { o := PatchOp("T-1"); o.Decided = T0; return o }(),
		"edited time":  func() proposals.Op { o := PatchOp("T-1"); o.Edited = T0; return o }(),
		"claim until":  func() proposals.Op { o := PatchOp("T-1"); o.ClaimUntil = T0; return o }(),
		"nul in body": func() proposals.Op {
			o := PatchOp("T-1")
			o.Body = &proposals.Text{Base: "a", Proposed: "a\x00b"}
			return o
		}(),
		"nul in value": func() proposals.Op {
			o := PatchOp("T-1")
			o.Values[0].Proposed = json.RawMessage(`"a\u0000b"`)
			return o
		}(),
		"control in type": func() proposals.Op { o := PatchOp("T-1"); o.Type = "task\n"; return o }(),
		"long relation type": func() proposals.Op {
			o := RelateOp("T-1", "T-2")
			o.Relation.Type = strings.Repeat("r", proposals.MaxLabelRunes+1)
			return o
		}(),
	}
	for name, op := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{op}, T0)
			require.ErrorIs(t, err, proposals.ErrInvalid)
		})
	}
}

func testPurgeProposer(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	mine := withOps(t, s, 1, PatchOp("T-1"))
	theirs := create(t, s, NewChangeset(other, 2))
	require.NoError(t, s.PurgeProposer(ctx, agent.Identity))
	_, err := s.Get(ctx, mine.ID, T0)
	require.ErrorIs(t, err, proposals.ErrNotFound)
	_, err = s.Get(ctx, theirs.ID, T0)
	require.NoError(t, err)
	require.ErrorIs(t, s.PurgeProposer(ctx, ""), proposals.ErrInvalid)
}

func testHookInputChecks(t *testing.T, newStore Factory) {
	t.Helper()
	s := newStore(t)
	ctx := context.Background()
	require.ErrorIs(t, s.RenameEntity(ctx, "T-1", "T-1", T0), proposals.ErrInvalid)
	require.ErrorIs(t, s.RenameEntity(ctx, "T-1", "", T0), proposals.ErrInvalid)
	require.ErrorIs(t, s.RenameEntity(ctx, "T-1", "T-2@draft", T0), proposals.ErrInvalid)
	require.ErrorIs(t, s.MarkStale(ctx, "", T0), proposals.ErrInvalid)
	require.ErrorIs(t, s.PurgeEntity(ctx, "bad id", T0), proposals.ErrInvalid)
}

// faceless is the address of an entity of a type without faces, as the
// entity's own Ref gives it.
func faceless(id string) entity.Ref {
	e := entity.Entity{ID: id}
	return e.Ref()
}

func requireHighest(ctx context.Context, t *testing.T, s proposals.Store, prefix string, want int, now time.Time) {
	t.Helper()
	got, err := s.HighestReserved(ctx, prefix, now)
	require.NoError(t, err)
	require.Equal(t, want, got, "highest reserved number of %s", prefix)
}

func testReservedIDs(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	requireHighest(ctx, t, s, "T", 0, T0)
	first := create(t, s, NewChangeset(agent, 1))
	ops := []proposals.Op{
		CreateOp("T-9"), CreateOp("T-010"), CreateOp("t-0012"), CreateOp("TX-99"), CreateOp("T-13a"),
		CreateOp("T-99999999999999999999"), CreateOp("T-1000000000000000000"), PatchOp("T-50"), RelateOp("T-60", "T-61"),
		ChosenIDOp("T-777"),
	}
	_, err := s.Append(ctx, first.ID, agent, first.Source, ops, T0)
	require.NoError(t, err)
	for prefix, want := range map[string]int{"T": 12, "T-": 12, "t": 12, "TX": 99, "%": 0} {
		requireHighest(ctx, t, s, prefix, want, T0)
	}

	second := create(t, s, NewChangeset(other, 2))
	for name, id := range map[string]string{"same id": "T-9", "other case": "T-0012"} {
		_, err = s.Append(ctx, second.ID, other, second.Source, []proposals.Op{PatchOp("A-1"), CreateOp(id)}, T0)
		require.ErrorIs(t, err, proposals.ErrIDTaken, name)
	}
	_, err = s.Append(ctx, second.ID, other, second.Source, []proposals.Op{CreateOp("N-1"), CreateOp("n-1")}, T0)
	require.ErrorIs(t, err, proposals.ErrIDTaken, "twice in one append")
	got, err := s.Get(ctx, second.ID, T0)
	require.NoError(t, err)
	assert.Empty(t, got.Ops, "a refused append stores nothing")
	_, err = s.Append(ctx, first.ID, agent, first.Source, []proposals.Op{CreateOp("T-9")}, T0)
	require.ErrorIs(t, err, proposals.ErrIDTaken, "twice in one changeset")
	_, err = s.Append(ctx, second.ID, other, second.Source, []proposals.Op{PatchOp("T-9"), CreateOp("T-14")}, T0)
	require.NoError(t, err, "a patch of a proposed id is no create")
	_, err = s.Append(ctx, second.ID, other, second.Source, []proposals.Op{ChosenIDOp("T-777"), ChosenIDOp("T-9")}, T0)
	require.NoError(t, err, "a chosen id holds nothing, and is refused only when it is applied")
}

func testReservationEnds(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	later := T0.Add(time.Minute)
	ends := map[string]func(t *testing.T, s proposals.Store, cs proposals.Changeset) time.Time{
		"withdrawn": func(t *testing.T, s proposals.Store, cs proposals.Changeset) time.Time {
			t.Helper()
			_, err := s.Transition(ctx, cs.ID, []proposals.Status{proposals.StatusSubmitted},
				proposals.StatusWithdrawn, later.Add(day), later)
			require.NoError(t, err)
			return later
		},
		"rejected": func(t *testing.T, s proposals.Store, cs proposals.Changeset) time.Time {
			t.Helper()
			_, err := s.RejectOps(ctx, cs.ID, []int{1}, "alice", later.Add(day), later)
			require.NoError(t, err)
			return later
		},
		"expired": func(_ *testing.T, _ proposals.Store, cs proposals.Changeset) time.Time {
			return cs.Expires.Add(time.Second)
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			s := newStore(t)
			const held = 7
			cs := withOps(t, s, 1, CreateOp("T-7"), PatchOp("A-1")) //nolint:contextcheck // seeds the store
			requireHighest(ctx, t, s, "T", held, later)
			now := end(t, s, cs)
			requireHighest(ctx, t, s, "T", 0, now)
			next := NewChangeset(other, 2)
			next.Expires = now.Add(day)
			_, err := s.Create(ctx, next, now)
			require.NoError(t, err)
			_, err = s.Append(ctx, next.ID, other, next.Source, []proposals.Op{CreateOp("T-7")}, now)
			require.NoError(t, err, "the id is free again")
		})
	}
}

func testConcurrentSameID(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	const racers = 8
	sets := make([]proposals.Changeset, 0, racers)
	for n := range racers {
		sets = append(sets, create(t, s, NewChangeset(agent, n+1)))
	}
	var wg sync.WaitGroup
	var won atomic.Int32
	for _, cs := range sets {
		wg.Go(func() {
			_, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{CreateOp("T-1")}, T0)
			switch {
			case err == nil:
				won.Add(1)
			case !errors.Is(err, proposals.ErrIDTaken):
				t.Errorf("append: %v", err)
			}
		})
	}
	wg.Wait()
	assert.Equal(t, int32(1), won.Load())
}

// testConcurrentCreateAppend runs the two writes that both serialize on a
// store-wide lock. A wrong lock order shows as a deadlock error or a timeout.
func testConcurrentCreateAppend(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()
	s := newStore(t)
	const rounds = 8
	cs := create(t, s, NewChangeset(agent, 1))
	var wg sync.WaitGroup
	for n := range rounds {
		wg.Go(func() {
			_, err := s.Append(ctx, cs.ID, agent, cs.Source, []proposals.Op{CreateOp(fmt.Sprintf("T-%d", n))}, T0)
			if err != nil {
				t.Errorf("append: %v", err)
			}
		})
		wg.Go(func() {
			if _, err := s.Create(ctx, NewChangeset(other, rounds+n), T0); err != nil {
				t.Errorf("create: %v", err)
			}
		})
	}
	wg.Wait()
	got, err := s.Get(ctx, cs.ID, T0)
	require.NoError(t, err)
	assert.Len(t, got.Ops, rounds)
}
