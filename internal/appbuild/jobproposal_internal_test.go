package appbuild

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
)

// TestAutomationJobs_NameTheProposal: a job's writes name the accepted
// changeset that triggered it, and a run that covers several saves names what
// the latest of them had (TKT-OS513VI).
func TestAutomationJobs_NameTheProposal(t *testing.T) {
	proposal := audit.Proposal{Changeset: "CS-1", Identity: "bot", User: "bot", Tool: "mcp", EditedBy: "edith"}
	recorded := audit.Proposal{Changeset: "CS-1", Identity: "bot", User: "bot", Tool: "mcp"}
	direct := context.Background
	proposed := func() context.Context { return audit.WithProposal(direct(), proposal) }

	t.Run("foreground", func(t *testing.T) {
		r := &fakeJobRunner{}
		a := newTestJobs(t, jobsRules(""), nil, r)
		require.NoError(t, a.EnqueueScript(proposed(), note1))
		require.Equal(t, []audit.Proposal{recorded}, r.proposals)
	})

	for _, tc := range []struct {
		name          string
		first, second func() context.Context
		want          []audit.Proposal
	}{
		{"proposal then direct save", proposed, direct, []audit.Proposal{recorded, {}}},
		{"direct save then proposal", direct, proposed, []audit.Proposal{{}, {Changeset: "CS-1"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &fakeJobRunner{started: make(chan struct{}), gate: make(chan struct{})}
			a := newTestJobs(t, jobsRules(""), startedQueue(t), r)
			require.NoError(t, a.EnqueueScript(tc.first(), note1))
			<-r.started
			require.NoError(t, a.EnqueueScript(tc.second(), note1))
			close(r.gate)
			require.Eventually(t, func() bool { return r.count() == 2 }, 5*time.Second, 5*time.Millisecond)
			r.mu.Lock()
			defer r.mu.Unlock()
			require.Equal(t, tc.want, r.proposals)
		})
	}

	t.Run("later proposal is named by its changeset", func(t *testing.T) {
		require.Equal(t, audit.Proposal{Changeset: "CS-2"}, proposalOfRun(recorded, string(newToken(1, "CS-2"))))
	})

	t.Run("later save by an older binary names nobody", func(t *testing.T) {
		require.Zero(t, proposalOfRun(recorded, "abc/2"))
	})

	t.Run("no token", func(t *testing.T) {
		require.Equal(t, recorded, proposalOfRun(recorded, ""))
	})

	t.Run("queued deleted job", func(t *testing.T) {
		r := &fakeJobRunner{}
		a := newDeletedJobs(t, startedQueue(t), r, nil)
		require.NoError(t, a.EntityStateDeleted(proposed(), deletedNote("note")))
		require.Eventually(t, func() bool { return r.count() == 1 }, 5*time.Second, 5*time.Millisecond)
		r.mu.Lock()
		defer r.mu.Unlock()
		require.Equal(t, []audit.Proposal{recorded}, r.proposals)
	})

	t.Run("no name is stored in the state", func(t *testing.T) {
		kv := &mapKV{m: map[string][]byte{}}
		a, err := newAutomationJobs(jobsRules(""), kv, noEntities{}, &dupQueue{})
		require.NoError(t, err)
		require.NoError(t, a.bind(&fakeJobRunner{}, nil))
		require.NoError(t, a.EnqueueScript(proposed(), note1))
		require.NotEmpty(t, kv.m)
		for _, v := range kv.m {
			require.Equal(t, "CS-1", tokenChangeset(string(v)))
			require.Less(t, len(v), 50, "nonce, changeset and hops only: %s", v)
		}
	})
}

func TestTokenChangeset(t *testing.T) {
	for _, tc := range []struct{ name, token, want string }{
		{"changeset", string(newToken(3, "CS/1.x\x00é")), "CS/1.x\x00é"},
		{"direct save", string(newToken(3, "")), ""},
		{"older binary", "abc/3", ""},
		{"none", "", ""},
		{"broken", "abc.%%/3", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tokenChangeset(tc.token))
		})
	}
}

// TestAutomationJobs_BrokenProposalStillRuns: the proposal is for the record
// only, so a payload whose proposal cannot be read is still a valid job.
func TestAutomationJobs_BrokenProposalStillRuns(t *testing.T) {
	m := automationJobPayload{Automation: "push", LuaFile: "push.lua", ID: "NOTE-1"}.toMap()
	require.NotContains(t, m, "proposal")
	m["proposal"] = "{"
	got, err := payloadFromMap(m)
	require.NoError(t, err)
	require.True(t, got.Proposal.IsZero())
}
