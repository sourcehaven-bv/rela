package proposer

import (
	"context"
	"errors"
	"log/slog"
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
	"github.com/Sourcehaven-BV/rela/internal/testutil/logtest"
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

// TestUserKeyOf: an erasure needs only the user and the organization to find
// what every client of that person proposed.
func TestUserKeyOf(t *testing.T) {
	t.Parallel()
	key := func(p principal.Principal) string {
		t.Helper()
		got, err := UserKeyOf(p)
		require.NoError(t, err)
		return got
	}
	base := key(principal.Verified("alice", "", "org", "", nil))
	client := principal.VerifiedFrom("alice", "mcp", principal.Claims{
		OrgID: "org", OrgSlug: "slug", Scopes: []string{"a"}, PrincipalType: "agent", Roles: []string{"r"},
	})
	client.RawUser = "alice@example.org"
	assert.Equal(t, base, key(client))
	assert.NotEqual(t, base, key(principal.Verified("bob", "", "org", "", nil)))
	assert.NotEqual(t, base, key(principal.Verified("alice", "", "other org", "", nil)))
	assert.NotEqual(t, base, key(principal.Principal{User: "alice"}))
	_, err := UserKeyOf(principal.Principal{User: principal.Unknown})
	require.ErrorIs(t, err, ErrNoPrincipal)
	for _, p := range []principal.Principal{
		{User: "a\xff"}, {User: "a", Tool: "\xff"}, {User: "a", RawUser: "\xff"},
		principal.VerifiedFrom("a", "mcp", principal.Claims{Scopes: []string{"\xff"}}),
	} {
		_, err = UserKeyOf(p)
		require.ErrorIs(t, err, errName)
		_, err = IdentityOf(p, "mcp")
		require.ErrorIs(t, err, errName)
	}
}

func TestScheduleSource(t *testing.T) {
	t.Parallel()
	got, err := ScheduleSource("notes")
	require.NoError(t, err)
	assert.Equal(t, "schedule:notes", got)
	for _, task := range []string{"", strings.Repeat("x", proposals.MaxLabelRunes-len(proposals.SchedulePrefix)+1), "a\nb"} {
		_, err = ScheduleSource(task)
		require.Error(t, err)
	}
	_, err = ScheduleSource(strings.Repeat("x", proposals.MaxLabelRunes-len(proposals.SchedulePrefix)))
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
		require.NoError(t, proposals.CheckText("code", w.Code, proposals.MaxLabelRunes))
		require.NoError(t, proposals.CheckText("path", w.Path, proposals.MaxLabelRunes))
		require.NoError(t, proposals.CheckText("detail", w.Detail, proposals.MaxNoteRunes))
	}
	assert.Equal(t, "c", got[0].Code)
	assert.Equal(t, "/p", got[0].Path)
	assert.True(t, strings.HasPrefix(got[0].Detail, "line break "))
	assert.Equal(t, proposals.Warning{Code: moreWarnings, Detail: "and 6 more warnings"}, got[proposals.MaxWarnings-1])
	assert.Len(t, storedWarnings(ws[:proposals.MaxWarnings]), proposals.MaxWarnings)
	assert.Equal(t, []proposals.Warning{{Code: "c"}}, storedWarnings([]entity.Warning{{Code: "c"}}))

	fits := "/" + strings.Repeat("a", proposals.MaxLabelRunes-1)
	long := storedWarnings([]entity.Warning{{Code: "c", Path: fits}, {Code: "c", Path: fits + "b"}})
	assert.Equal(t, fits, long[0].Path, "a path that fits is kept whole")
	assert.Empty(t, long[1].Path, "a path too long is dropped, not cut")
}

func TestLimiter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	drain := func(identity string, n int) {
		t.Helper()
		for range n {
			ok, _ := l.take(identity, identityLimit, now)
			require.True(t, ok)
		}
	}
	drain("a", rateBurst)
	ok, report := l.take("a", identityLimit, now)
	assert.False(t, ok)
	assert.True(t, report)
	ok, report = l.take("a", identityLimit, now.Add(-time.Hour))
	assert.False(t, ok, "a clock that goes back gives nothing")
	assert.False(t, report)
	now = now.Add(reportEvery - time.Second)
	drain("a", int(reportEvery/time.Second-1)*ratePerSecond)
	_, report = l.take("a", identityLimit, now)
	assert.False(t, report)
	now = now.Add(time.Second)
	drain("a", ratePerSecond)
	_, report = l.take("a", identityLimit, now)
	assert.True(t, report)
}

// TestLimiter_PerUser: varying the identity gives no more room than the user has,
// and scheduled tasks of one system user do not use up each other's.
func TestLimiter_PerUser(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	by := func(identity string) proposals.Proposer {
		return proposals.Proposer{Identity: identity, UserKey: "user"}
	}
	for i := range userFactor * rateBurst {
		ok, _ := l.allow(by(strconv.Itoa(i)), "mcp", now)
		require.True(t, ok)
	}
	ok, report := l.allow(by("new"), "mcp", now)
	assert.False(t, ok)
	assert.True(t, report)
	_, report = l.allow(by("newer"), "mcp", now)
	assert.False(t, report, "one report for the user, not one per identity")
	for i := range userFactor * rateBurst {
		ok, _ = l.allow(by("task"+strconv.Itoa(i)), "schedule:x", now)
		require.True(t, ok)
	}
	ok, _ = l.allow(proposals.Proposer{Identity: "i", UserKey: "other"}, "mcp", now)
	assert.True(t, ok)
}

// TestFailed_Logs: a failure is logged also when the time was up, and not when
// the caller went away.
//
//nolint:paralleltest // it replaces the default logger
func TestFailed_Logs(t *testing.T) {
	logged := logtest.Capture(t, slog.LevelError)
	expired, cancel := context.WithTimeout(context.Background(), -time.Second)
	defer cancel()
	require.Error(t, failed(expired, "reason", errors.New("too late")))
	assert.Contains(t, logged(), "too late")
	gone, cancelGone := context.WithCancel(context.Background())
	cancelGone()
	require.Error(t, failed(gone, "reason", errors.New("went away")))
	assert.NotContains(t, logged(), "went away")
}

// TestLimiter_Bounded: a flood of identities neither grows the table without
// end nor gives a proposer that ran out a new start.
func TestLimiter_Bounded(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter()
	for range maxBuckets - 1 {
		l.take(strconv.Itoa(len(l.buckets)), identityLimit, now)
	}
	now = now.Add(time.Second)
	for range rateBurst {
		l.take("spent", identityLimit, now)
	}
	l.take("new", identityLimit, now)
	assert.LessOrEqual(t, len(l.buckets), maxBuckets)
	ok, _ := l.take("spent", identityLimit, now)
	assert.False(t, ok)

	l = NewLimiter()
	for i := range maxBuckets + 5 {
		l.take(strconv.Itoa(i), identityLimit, now.Add(time.Duration(i)*time.Microsecond))
	}
	assert.Len(t, l.buckets, maxBuckets)
	assert.NotContains(t, l.buckets, "0", "the one unused for longest goes")
}
