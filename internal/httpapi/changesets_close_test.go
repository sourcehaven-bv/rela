package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/acl/acltest"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

func submittedForClose(t *testing.T, f changesetFixture) string {
	t.Helper()
	ctx := t.Context()
	now := time.Now()
	who := proposals.Proposer{Identity: "agent-key", User: "robot", Tool: "mcp", UserKey: "user-key"}
	cs := proposalstest.NewChangeset(who, 1)
	cs.Expires = now.Add(time.Hour)
	stored, err := f.kept.Create(ctx, cs, now)
	require.NoError(t, err)
	ops := []proposals.Op{proposalstest.PatchOp("UNREADABLE"), proposalstest.PatchOp("ERASED")}
	_, err = f.kept.Append(ctx, cs.ID, who, cs.Source, stored.Revision, ops, now)
	require.NoError(t, err)
	_, err = f.kept.Transition(ctx, cs.ID, who, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, cs.Expires, now)
	require.NoError(t, err)
	_, err = f.kept.EraseEntity(ctx, entity.Ref{ID: "ERASED"}, now)
	require.NoError(t, err)
	return cs.ID
}

func TestChangesetClose(t *testing.T) {
	f := newChangesetFixture(t, 1)
	id := submittedForClose(t, f)
	d, err := acl.NewDeclarative(&acl.Policy{
		Roles:       map[string]acl.RoleDef{"reviewer": {Permissions: []string{acl.PermProposalsReview}}},
		Assignments: map[string]string{"alice": "reviewer"}}, acl.NullGraph{}, acl.NullGraphQueryer{})
	require.NoError(t, err)
	log := audit.NewMemory()
	closer, err := proposer.NewCloser(proposer.CloseDeps{Store: f.kept,
		Policy: d, Clock: proposer.SystemClock{}, Audit: log})
	require.NoError(t, err)
	require.NoError(t, SetChangesetCloser(f.app, closer))
	post := func(ctx context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, changesetsPath+"/"+id+"/_close", http.NoBody).WithContext(ctx)
		rec := httptest.NewRecorder()
		require.True(t, f.app.serveCloseChangeset(rec, r))
		return rec
	}
	live := acltest.Bind(principalCtx("alice"), t, d)
	for _, ctx := range []context.Context{t.Context(), principalCtx("alice"), acltest.Bind(principalCtx("bob"), t, d),
		writemode.With(live, writemode.Propose)} {
		require.Equal(t, http.StatusForbidden, post(ctx).Code)
	}
	require.Empty(t, log.Records())
	rec := post(live)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.JSONEq(t, `{"rejected":2}`, rec.Body.String())
	require.Equal(t, http.StatusConflict, post(live).Code)
	cs, err := f.kept.Get(t.Context(), id, time.Now())
	require.NoError(t, err)
	require.Equal(t, proposals.StatusRejected, cs.Status)
	require.True(t, cs.Ops[1].Erased)
	require.Len(t, log.Records(), 1)
	record := log.Records()[0]
	require.Equal(t, audit.OpCloseProposal, record.Op)
	require.Equal(t, "alice", record.Principal.User)
	require.Equal(t, id, record.ProposedBy.Changeset)
	require.Equal(t, "agent-key", record.ProposedBy.Identity)
	require.Equal(t, "robot", record.ProposedBy.User)
	require.NotContains(t, record.Summary, "UNREADABLE")
	require.NotContains(t, record.Summary, "ERASED")
}

type closeClock struct{ now time.Time }

func (c closeClock) Now() time.Time { return c.now }

func TestChangesetCloseClaims(t *testing.T) {
	f := newChangesetFixture(t, 1)
	id := submittedForClose(t, f)
	ctx := principalCtx("alice")
	now := time.Now()
	_, err := f.kept.ClaimOps(ctx, id, proposals.Claim{Seqs: []int{1}, By: "other", Token: strings.Repeat("a", 32),
		Until: now.Add(time.Minute)}, now)
	require.NoError(t, err)
	for _, at := range []time.Time{now, now.Add(2 * time.Minute)} {
		c, makeErr := proposer.NewCloser(proposer.CloseDeps{Store: f.kept,
			Policy: acl.NopACL{}, Clock: closeClock{at}, Audit: audit.Nop{}})
		require.NoError(t, makeErr)
		_, closeErr := c.Close(ctx, id)
		require.ErrorIs(t, closeErr, proposals.ErrConflict)
	}
	c, err := proposer.NewCloser(proposer.CloseDeps{Store: f.kept,
		Policy: acl.ReadOnlyACL{}, Clock: closeClock{now}, Audit: audit.Nop{}})
	require.NoError(t, err)
	_, err = c.Close(ctx, id)
	require.ErrorIs(t, err, proposer.ErrReviewDenied)
}

func TestChangesetCloseReviewerLabel(t *testing.T) {
	f := newChangesetFixture(t, 1)
	id := submittedForClose(t, f)
	log := audit.NewMemory()
	closer, err := proposer.NewCloser(proposer.CloseDeps{Store: f.kept, Policy: acl.NopACL{},
		Clock: proposer.SystemClock{}, Audit: log})
	require.NoError(t, err)
	name := strings.Repeat("x", proposals.MaxLabelRunes+1)
	_, err = closer.Close(principalCtx(name), id)
	require.NoError(t, err)
	cs, err := f.kept.Get(t.Context(), id, time.Now())
	require.NoError(t, err)
	require.Len(t, []rune(cs.Ops[0].DecidedBy), proposals.MaxLabelRunes)
	require.Equal(t, name, log.Records()[0].Principal.User)
}
