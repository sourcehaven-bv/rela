package proposals_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/filelock"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/kvproposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/state"
	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
)

func memStore(t *testing.T) proposals.Store {
	t.Helper()
	mem := storage.NewMemFS()
	require.NoError(t, mem.MkdirAll("/root", 0o755))
	rfs, err := rooted.New(mem, "/root")
	require.NoError(t, err)
	s, err := kvproposals.New(state.NewFSKV(rfs), filelock.ProcessPrivate{})
	require.NoError(t, err)
	return s
}

// TestContract runs the conformance suite here too, so the state machine in
// this package is covered by its own test run.
func TestContract(t *testing.T) {
	proposalstest.RunAll(t, memStore)
}

func TestCanTransition(t *testing.T) {
	tests := []struct {
		from, to proposals.Status
		want     bool
	}{
		{proposals.StatusOpen, proposals.StatusSubmitted, true},
		{proposals.StatusOpen, proposals.StatusWithdrawn, true},
		{proposals.StatusSubmitted, proposals.StatusWithdrawn, true},
		{proposals.StatusStale, proposals.StatusWithdrawn, true},
		{proposals.StatusStale, proposals.StatusSubmitted, false},
		{proposals.StatusSubmitted, proposals.StatusOpen, false},
		{proposals.StatusWithdrawn, proposals.StatusSubmitted, false},
		{proposals.StatusOpen, proposals.StatusAccepted, false},
		{proposals.StatusAccepted, proposals.StatusWithdrawn, false},
	}
	for _, tc := range tests {
		t.Run(string(tc.from)+"->"+string(tc.to), func(t *testing.T) {
			assert.Equal(t, tc.want, proposals.CanTransition(tc.from, tc.to))
		})
	}
}

func TestDeriveStatus(t *testing.T) {
	now := proposalstest.T0
	ops := func(states ...proposals.OpState) []proposals.Op {
		out := make([]proposals.Op, len(states))
		for i, s := range states {
			out[i] = proposals.Op{State: s, ClaimUntil: now.Add(time.Minute)}
		}
		return out
	}
	tests := []struct {
		name string
		ops  []proposals.Op
		want proposals.Status
		done bool
	}{
		{"all accepted", ops(proposals.OpAccepted, proposals.OpAccepted), proposals.StatusAccepted, true},
		{"all rejected", ops(proposals.OpRejected, proposals.OpStale), proposals.StatusRejected, true},
		{"mixed", ops(proposals.OpAccepted, proposals.OpStale), proposals.StatusPartial, true},
		{"pending", ops(proposals.OpAccepted, proposals.OpPending), "", false},
		{"applying", ops(proposals.OpApplying), "", false},
		{"all stale", ops(proposals.OpStale, proposals.OpStale), proposals.StatusStale, true},
		{"no ops", nil, proposals.StatusStale, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, done := proposals.DeriveStatus(tc.ops, now)
			assert.Equal(t, tc.done, done)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := proposals.Cursor{Created: proposalstest.T0, ID: "CS-ABC123"}
	got, ok, err := proposals.DecodeCursor(c.Encode())
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, c, got)
	_, ok, err = proposals.DecodeCursor("")
	require.NoError(t, err)
	assert.False(t, ok)
	for _, bad := range []string{"%%", "bm90LWEtY3Vyc29y", "MTIzfGJhZA"} {
		_, _, err := proposals.DecodeCursor(bad)
		require.ErrorIs(t, err, proposals.ErrInvalid, bad)
	}
}

func TestClampLimit(t *testing.T) {
	assert.Equal(t, proposals.MaxPage, proposals.ClampLimit(0))
	assert.Equal(t, proposals.MaxPage, proposals.ClampLimit(-1))
	assert.Equal(t, proposals.MaxPage, proposals.ClampLimit(proposals.MaxPage+1))
	assert.Equal(t, 5, proposals.ClampLimit(5))
}

func TestCheckText(t *testing.T) {
	for name, s := range map[string]string{
		"tab": "a\tb", "cr": "a\rb", "u2028": "a\u2028b", "u2029": "a\u2029b", "u0085": "a\u0085b",
		"lrm": "a\u200Eb", "rlo": "a\u202Eb", "isolate": "a\u2066b", "invalid": "\xc3",
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, proposals.CheckText("note", s, 100), proposals.ErrInvalid)
		})
	}
	require.NoError(t, proposals.CheckText("note", "Plain note, with ünïcode.", 100))
	require.ErrorIs(t, proposals.CheckText("note", strings.Repeat("é", 11), 10), proposals.ErrInvalid)
}

func TestCheckValuesRejectsDuplicates(t *testing.T) {
	v := proposals.Value{Property: "title", Proposed: json.RawMessage(`"x"`)}
	require.ErrorIs(t, proposals.CheckValues([]proposals.Value{v, v}), proposals.ErrInvalid)
	tooMany := make([]proposals.Value, proposals.MaxValues+1)
	require.ErrorIs(t, proposals.CheckValues(tooMany), proposals.ErrInvalid)
}

func TestErrorsNameNoValue(t *testing.T) {
	secret := "s3cr3t-value"
	op := proposalstest.PatchOp("T-1")
	op.Values[0].Proposed = json.RawMessage(secret)
	err := proposals.CheckOp(op)
	require.ErrorIs(t, err, proposals.ErrInvalid)
	assert.NotContains(t, err.Error(), secret)
}

func TestCheckOp_RefusesErasureFields(t *testing.T) {
	cases := []struct {
		name string
		set  func(*proposals.Op)
	}{
		{"erased", func(op *proposals.Op) { op.Erased = true }},
		{"target erased", func(op *proposals.Op) { op.TargetErased = true }},
		{"erased bytes", func(op *proposals.Op) { op.ErasedBytes = 10 }},
		{"size shift", func(op *proposals.Op) { op.SizeShift = -10 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			op := proposalstest.PatchOp("T-1")
			require.NoError(t, proposals.CheckOp(op))
			tc.set(&op)
			require.ErrorIs(t, proposals.CheckOp(op), proposals.ErrInvalid)
		})
	}
}

// TestCheckOp_RefusesResolutions pins that a proposer cannot hand in an op
// that a reviewer seems to have resolved.
func TestCheckOp_RefusesResolutions(t *testing.T) {
	op := proposalstest.PatchOp("T-1")
	op.Resolved = []proposals.Resolution{{
		Property: "title", Choice: proposals.ChoiceTakeProposed, Version: "v", By: "alice",
	}}
	require.ErrorIs(t, proposals.CheckOp(op), proposals.ErrInvalid)
}
