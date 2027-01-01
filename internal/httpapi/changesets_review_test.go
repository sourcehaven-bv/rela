package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/aclstore"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposals/proposalstest"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

func reviewFixture(t *testing.T) (changesetFixture, *http.ServeMux) {
	t.Helper()
	f := newChangesetFixture(t, 2)
	users := memstore.New()
	review := acl.RoleDef{Read: []string{"ticket"}, Permissions: []string{acl.PermProposalsReview}}
	review.Visible = map[string][]acl.FieldGrant{"ticket": {{Field: "title"}}}
	author := review
	author.Create = []string{"ticket"}
	d, err := acl.NewDeclarative(&acl.Policy{
		UserEntityType: "person", PrincipalProperty: "sub", UnmatchedPrincipal: acl.UnmatchedReject,
		Roles:       map[string]acl.RoleDef{"review": review, "author": author, "blocked": {Permissions: review.Permissions}},
		Assignments: map[string]string{"alice": "review", "eve": "blocked", "carol": "author"}}, aclstore.MustNewGraph(users), users,
		acl.WithPrincipalLookup(aclstore.MustNewPrincipalLookup(users)))
	require.NoError(t, err)
	f.d = d
	closer, err := proposer.NewCloser(proposer.CloseDeps{Store: f.kept, Policy: d, Clock: proposer.SystemClock{}, Audit: audit.Nop{}})
	require.NoError(t, err)
	require.NoError(t, SetChangesetCloser(f.app, closer))
	mux := http.NewServeMux()
	f.app.registerAPIV1Routes(mux)
	return f, mux
}

func reviewRequest(
	t *testing.T, f changesetFixture, mux *http.ServeMux, user, id string, world worldHandle,
) *httptest.ResponseRecorder {
	t.Helper()
	ctx := withWorld(gateCtxFor(principalCtx(user), t, f.d), world)
	req := httptest.NewRequest(http.MethodGet, changesetsPath+"/"+id, http.NoBody).WithContext(ctx)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func submitReview(t *testing.T, f changesetFixture, ops ...proposals.Op) string {
	t.Helper()
	now := time.Now()
	who := proposals.Proposer{Identity: "agent-key", User: "robot", Tool: "mcp", UserKey: "user-key"}
	cs := proposalstest.NewChangeset(who, 91)
	cs.Expires = now.Add(time.Hour)
	saved, err := f.kept.Create(t.Context(), cs, now)
	require.NoError(t, err)
	_, err = f.kept.Append(t.Context(), cs.ID, who, cs.Source, saved.Revision, ops, now)
	require.NoError(t, err)
	_, err = f.kept.Transition(t.Context(), cs.ID, who, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, cs.Expires, now)
	require.NoError(t, err)
	return cs.ID
}

func TestChangesetReviewSummary(t *testing.T) {
	f, mux := reviewFixture(t)
	id := submitReview(t, f, proposalstest.PatchOp("TKT-0001"), proposalstest.PatchOp("MISSING"),
		proposalstest.RelateOp("TKT-0001", "TKT-0002"), proposalstest.RelateOp("TKT-0002", "MISSING"),
		proposalstest.CreateOp("TKT-NEW"))
	get := func(user string) *httptest.ResponseRecorder {
		return reviewRequest(t, f, mux, user, id, defaultWorldHandle())
	}
	require.Equal(t, http.StatusForbidden, get("bob").Code)
	require.Equal(t, http.StatusNotFound, get("eve").Code)
	rec := get("alice")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body v1.ChangesetReview
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Ops, 2)
	require.Equal(t, 3, body.Hidden)
	for _, secret := range []string{"agent-key", "robot", "MISSING", "TKT-NEW", "from note", "\"old\"", "\"new\"", "base_version"} {
		require.NotContains(t, rec.Body.String(), secret)
	}
	rec = get("carol")
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "TKT-NEW")
	require.Equal(t, http.StatusNotFound, reviewRequest(t, f, mux, "carol", id, worldHandle{denied: true}).Code)
	world := worldHandle{scope: store.NewWorldScope(map[string]store.TypeResolution{"ticket": {Fallback: store.FallbackExclude}})}
	require.Equal(t, http.StatusNotFound, reviewRequest(t, f, mux, "carol", id, world).Code)
	require.True(t, worldCapablePath(changesetsPath+"/"+id))
	require.False(t, worldCapablePath(changesetsPath+"/"+id+"/_close"))
}

func TestChangesetReviewSummaryHidden(t *testing.T) {
	f, mux := reviewFixture(t)
	missing := reviewRequest(t, f, mux, "alice", "CS-UNKNOWN", defaultWorldHandle())
	require.Equal(t, http.StatusNotFound, missing.Code)
	for _, id := range []string{submittedForClose(t, f), f.propose(t, "alice", 2)} {
		rec := reviewRequest(t, f, mux, "alice", id, defaultWorldHandle())
		require.Equal(t, http.StatusNotFound, rec.Code)
		require.Equal(t, withoutInstance(t, missing.Body.String()), withoutInstance(t, rec.Body.String()))
	}
}

func TestChangesetReviewClaimExpiry(t *testing.T) {
	f, mux := reviewFixture(t)
	id := submitReview(t, f, proposalstest.PatchOp("TKT-0001"))
	now := time.Now()
	_, err := f.kept.ClaimOps(t.Context(), id, proposals.Claim{
		Seqs: []int{1}, By: "other", Token: strings.Repeat("b", 32), Until: now.Add(time.Minute),
	}, now)
	require.NoError(t, err)
	for _, tc := range []struct {
		at    time.Time
		state string
	}{{now, "applying"}, {now.Add(2 * time.Minute), "pending"}} {
		closer, makeErr := proposer.NewCloser(proposer.CloseDeps{
			Store: f.kept, Policy: f.d, Clock: closeClock{now: tc.at}, Audit: audit.Nop{},
		})
		require.NoError(t, makeErr)
		require.NoError(t, SetChangesetCloser(f.app, closer))
		rec := reviewRequest(t, f, mux, "alice", id, defaultWorldHandle())
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body v1.ChangesetReview
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Len(t, body.Ops, 1)
		require.Equal(t, tc.state, body.Ops[0].State)
	}
}

func TestChangesetReviewBudget(t *testing.T) {
	measure := func(n int) int {
		f, mux := reviewFixture(t)
		ops := make([]proposals.Op, n)
		for i := range ops {
			ops[i] = proposalstest.PatchOp("TKT-0001")
		}
		id := submitReview(t, f, ops...)
		counted := &countedResolver{changesetResolver: f.app.changesets.resolver}
		f.app.changesets.resolver = counted
		before := f.ctr()
		rec := reviewRequest(t, f, mux, "alice", id, defaultWorldHandle())
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, 1, counted.batches)
		return f.ctr() - before
	}
	require.Equal(t, measure(1), measure(50))
}

func TestChangesetReviewOmitsChangedFields(t *testing.T) {
	f, mux := reviewFixture(t)
	patch := proposalstest.PatchOp("TKT-0001")
	patch.Type = "ticket"
	secret := proposals.Value{Property: "private_note", Proposed: json.RawMessage(`"private"`)}
	patch.Values = append(patch.Values, secret)
	create := proposalstest.CreateOp("TKT-NEW")
	create.Values = []proposals.Value{secret}
	link := proposalstest.RelateOp("TKT-0001", "TKT-0002")
	link.Relation.Values = []proposals.Value{secret}
	id := submitReview(t, f, patch, create, link)
	rec := reviewRequest(t, f, mux, "carol", id, defaultWorldHandle())
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body v1.ChangesetReview
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Len(t, body.Ops, 3)
	for _, op := range body.Ops {
		require.Equal(t, []string{}, op.Properties)
	}
	require.NotContains(t, rec.Body.String(), "private_note")
}
