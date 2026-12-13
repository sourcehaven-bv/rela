package proposer

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

func TestIdentityOf(t *testing.T) {
	t.Parallel()
	id := func(p principal.Principal, source string) string {
		t.Helper()
		got, err := IdentityOf(p, source)
		require.NoError(t, err)
		return got
	}
	with := func(user string, c principal.Claims) principal.Principal {
		return principal.VerifiedFrom(user, "mcp", c)
	}
	base := id(with("alice", principal.Claims{Scopes: []string{"a", "b"}}), "mcp")
	assert.Equal(t, base, id(with("alice", principal.Claims{
		Scopes: []string{"b", "a", "b"}, Email: "a@example.org", Roles: []string{"r"},
	}), "mcp"), "a token refresh keeps it")
	assert.Equal(t, base, id(with("alice", principal.Claims{Scopes: []string{"a", "b"}}), "other client"))
	different := map[string]string{
		"user":     id(with("bob", principal.Claims{Scopes: []string{"a", "b"}}), "mcp"),
		"scopes":   id(with("alice", principal.Claims{Scopes: []string{"a"}}), "mcp"),
		"type":     id(with("alice", principal.Claims{Scopes: []string{"a", "b"}, PrincipalType: "agent"}), "mcp"),
		"task":     id(with("alice", principal.Claims{Scopes: []string{"a", "b"}}), "schedule:x"),
		"2nd task": id(with("alice", principal.Claims{Scopes: []string{"a", "b"}}), "schedule:y"),
	}
	seen := map[string]bool{base: true}
	for name, got := range different {
		assert.False(t, seen[got], "another %s is another proposer", name)
		seen[got] = true
	}
	for _, p := range []principal.Principal{{}, {Tool: "mcp"}, {User: principal.Unknown}} {
		_, err := IdentityOf(p, "mcp")
		require.ErrorIs(t, err, ErrNoPrincipal)
	}
}

func TestScheduleSource(t *testing.T) {
	t.Parallel()
	got, err := ScheduleSource("notes")
	require.NoError(t, err)
	assert.Equal(t, "schedule:notes", got)
	for _, task := range []string{"", strings.Repeat("x", proposals.MaxLabelRunes-len(schedulePrefix)+1), "a\nb"} {
		_, err = ScheduleSource(task)
		require.Error(t, err)
	}
	_, err = ScheduleSource(strings.Repeat("x", proposals.MaxLabelRunes-len(schedulePrefix)))
	require.NoError(t, err)
}

func TestChangesetIDs(t *testing.T) {
	t.Parallel()
	require.NoError(t, proposals.CheckID(RunChangesetID("run")))
	first, again := RunChangesetID("run"), RunChangesetID("run")
	assert.Equal(t, first, again)
	assert.NotEqual(t, RunChangesetID("run"), RunChangesetID("run2"))
	one, err := randomChangesetID()
	require.NoError(t, err)
	two, err := randomChangesetID()
	require.NoError(t, err)
	require.NoError(t, proposals.CheckID(one))
	assert.NotEqual(t, one, two)
}

// TestCodec_RoundTrip: an op that was stored plans like the one that was not.
func TestCodec_RoundTrip(t *testing.T) {
	t.Parallel()
	body, old := "new", "old"
	for name, p := range map[string]entitymanager.PlannedOp{
		"create": {Op: entitymanager.ChangeOp{
			Kind: entitymanager.ChangeCreate, Type: "page", Ref: entity.Ref{ID: "P-1", Face: "draft"}, Generated: true,
			Values: map[string]any{
				"n": 9007199254740993, "f": 1.5, "s": "<a> & b", "none": nil,
				"rows": []any{map[string]any{"key": "a", "n": 2}}, "list": []any{"x", "y"},
			},
			Content: &body,
		}},
		"patch": {
			Op: entitymanager.ChangeOp{
				Kind: entitymanager.ChangePatch, Type: "ticket", Ref: entity.Ref{ID: "T-1"},
				Values: map[string]any{"title": "x"}, Unset: []string{"points"}, Content: &body,
			},
			Base: map[string]any{"title": "y", "points": 3}, BaseContent: &old,
		},
		"delete": {
			Op:          entitymanager.ChangeOp{Kind: entitymanager.ChangeDelete, Type: "ticket", Ref: entity.Ref{ID: "T-1"}},
			BaseVersion: "v",
		},
		"relate": {Op: entitymanager.ChangeOp{
			Kind:     entitymanager.ChangeRelate,
			Relation: entity.RelationKey{From: "P-1", FromFace: "draft", Type: "links", To: "T-1"},
			Values:   map[string]any{"why": "x"}, Content: &body,
		}},
		"unrelate": {Op: entitymanager.ChangeOp{
			Kind: entitymanager.ChangeUnrelate, Relation: entity.RelationKey{From: "T-1", Type: "links", To: "T-2"},
		}},
	} {
		op, err := encodeOp(p)
		require.NoError(t, err, name)
		require.NoError(t, proposals.CheckOp(op), name)
		got, err := decodeOp(op)
		require.NoError(t, err, name)
		assert.Equal(t, p.Op, got, name)
	}
	_, err := encodeOp(entitymanager.PlannedOp{Op: entitymanager.ChangeOp{
		Kind: entitymanager.ChangeCreate, Type: "ticket", Variant: "v",
	}})
	require.Error(t, err)
	_, err = decodeOp(proposals.Op{Seq: 2, Values: []proposals.Value{{Property: "p", Proposed: []byte("{")}}})
	require.Error(t, err)
}

func TestStoredWarnings(t *testing.T) {
	t.Parallel()
	ws := make([]entity.Warning, proposals.MaxWarnings+5)
	for i := range ws {
		ws[i] = entity.Warning{Code: "c", Path: "/p", Detail: "line\nbreak\u202e\u2028" + strings.Repeat("é", 600) + "\xff"}
	}
	got := storedWarnings(ws)
	require.Len(t, got, proposals.MaxWarnings)
	for _, w := range got {
		require.NoError(t, proposals.CheckText("warning", w, proposals.MaxNoteRunes))
	}
	assert.True(t, strings.HasPrefix(got[0], "/p: line break "))
	assert.Equal(t, "and 6 more warnings", got[proposals.MaxWarnings-1])
	assert.Len(t, storedWarnings(ws[:proposals.MaxWarnings]), proposals.MaxWarnings)
	assert.Equal(t, []string{"c"}, storedWarnings([]entity.Warning{{Code: "c"}}))
}

func TestLimiter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	drain := func(identity string, n int) {
		t.Helper()
		for range n {
			ok, _ := l.allow(identity, now)
			require.True(t, ok)
		}
	}
	drain("a", rateBurst)
	ok, report := l.allow("a", now)
	assert.False(t, ok)
	assert.True(t, report)
	ok, report = l.allow("a", now.Add(-time.Hour))
	assert.False(t, ok, "a clock that goes back gives nothing")
	assert.False(t, report)
	now = now.Add(reportEvery - time.Second)
	drain("a", int(reportEvery/time.Second-1)*ratePerSecond)
	_, report = l.allow("a", now)
	assert.False(t, report)
	now = now.Add(time.Second)
	drain("a", ratePerSecond)
	_, report = l.allow("a", now)
	assert.True(t, report)
}

// TestLimiter_Bounded: a flood of identities neither grows the table without
// end nor gives a proposer that ran out a new start.
func TestLimiter_Bounded(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	for range maxBuckets - 1 {
		l.allow(strconv.Itoa(len(l.buckets)), now)
	}
	now = now.Add(time.Second)
	for range rateBurst {
		l.allow("spent", now)
	}
	l.allow("new", now)
	assert.LessOrEqual(t, len(l.buckets), maxBuckets)
	ok, _ := l.allow("spent", now)
	assert.False(t, ok)

	l = NewLimiter()
	for i := range maxBuckets + 5 {
		l.allow(strconv.Itoa(i), now.Add(time.Duration(i)*time.Microsecond))
	}
	assert.Len(t, l.buckets, maxBuckets)
	assert.NotContains(t, l.buckets, "0", "the one unused for longest goes")
}
