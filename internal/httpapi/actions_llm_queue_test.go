package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
	v1 "github.com/Sourcehaven-BV/rela/pkg/apiwire/v1"
)

func queuedAction(t *testing.T, batch bool, reply string) llmApp {
	t.Helper()
	action := batchTriageAction(5)
	if !batch {
		action.LLM.Batch = nil
	}
	action.LLM.Apply = dataentryconfig.LLMApplyQueue
	return buildLLMApp(t, llmFixture{meta: llmMeta(t), seed: batchTickets(2), read: []string{"ticket"}, action: action, reply: reply})
}

func wireFieldProposals(t *testing.T, a llmApp) changesetFixture {
	t.Helper()
	planner, err := entitymanager.NewChangesets(a.app.write.gated)
	require.NoError(t, err)
	w, err := proposer.New(proposer.Deps{
		Planner: planner, Store: a.kept, IDs: a.store, Audit: audit.Nop{}, Limiter: proposer.NewLimiter(),
		Clock: proposer.SystemClock{}, Lifetimes: llmMeta(t).ProposalLifetimes,
	})
	require.NoError(t, err)
	require.NoError(t, SetFieldProposer(a.app, w))
	require.NoError(t, SetChangesets(a.app, w))
	return changesetFixture{app: a.app, d: a.decl}
}

func TestQueuedFields(t *testing.T) {
	for _, tc := range []struct {
		name, reply, payload string
		count                int
	}{
		{"single", `{"set":{"priority":"high"}}`, `{"entity_id":"TKT-1"}`, 1},
		{"batch", `{"records":{"TKT-1":{"set":{"priority":"high"}},"TKT-2":{"set":{"priority":"high"}}}}`,
			`{"entity_ids":["TKT-1","TKT-2","TKT-404"]}`, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := queuedAction(t, tc.count == 2, tc.reply)
			f := wireFieldProposals(t, a)
			rec := postAction(principalCtx("alice"), t, a.app, a.decl, "triage", tc.payload)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.NotContains(t, rec.Body.String(), "high")
			if tc.count == 2 {
				require.Contains(t, rec.Body.String(), "Skipped 1")
			}
			require.Equal(t, principal.ToolDataEntry, toolForPath(ownLLMChangesetsPath))
			list := f.get(t, "alice", ownLLMChangesetsPath, writemode.Live)
			var got v1.ChangesetList
			require.NoError(t, json.Unmarshal(list.Body.Bytes(), &got), list.Body.String())
			require.Len(t, got.Changesets, 1)
			cs := got.Changesets[0]
			require.Contains(t, rec.Body.String(), cs.ID)
			require.Equal(t, "submitted", cs.Status)
			require.Equal(t, tc.count, cs.Changes)
			path := ownLLMChangesetsPath + "/" + cs.ID
			require.Equal(t, http.StatusNotFound, f.get(t, "bob", path, writemode.Live).Code)
			require.Equal(t, http.StatusNotFound, f.get(t, "alice", ownChangesetsPath+"/"+cs.ID, writemode.Live).Code)
			show := f.get(t, "alice", path, writemode.Live)
			require.Equal(t, http.StatusOK, show.Code)
			require.Contains(t, show.Body.String(), "priority")
			require.NotContains(t, show.Body.String(), "high")
			for _, e := range batchTickets(2) {
				row, err := a.store.GetEntity(t.Context(), entity.Ref{ID: e.ID})
				require.NoError(t, err)
				require.Equal(t, "low", row.Properties["priority"])
			}
		})
	}
}

func TestQueuedFieldsFailures(t *testing.T) {
	a := queuedAction(t, true, `{"records":{"TKT-1":{"set":{"priority":"high"}},"TKT-2":{"set":{"priority":"urgent"}}}}`)
	payload := `{"entity_ids":["TKT-1","TKT-2"]}`
	code, _, _ := a.runBatch(t, "alice", payload)
	require.Equal(t, http.StatusServiceUnavailable, code)
	require.Empty(t, a.chat.got)
	f := wireFieldProposals(t, a)
	code, _, _ = a.runBatch(t, "alice", payload)
	require.Equal(t, http.StatusUnprocessableEntity, code)
	var list v1.ChangesetList
	require.NoError(t, json.Unmarshal(f.get(t, "alice", ownLLMChangesetsPath, writemode.Live).Body.Bytes(), &list))
	require.Empty(t, list.Changesets)
}

type fullFieldQueue struct{ fieldProposer }

func (fullFieldQueue) OpenRun(context.Context, string, string) (*proposer.Session, error) {
	return nil, proposals.ErrLimit
}

func TestQueuedFieldsCapacity(t *testing.T) {
	a := queuedAction(t, false, "")
	a.app.write.llmProposals = fullFieldQueue{}
	code, _, _ := a.run(t, "alice")
	require.Equal(t, http.StatusTooManyRequests, code)
	require.Empty(t, a.chat.got)
}
