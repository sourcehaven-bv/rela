package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/actionproposal"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/store"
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

func TestQueuedLinkedProposals(t *testing.T) {
	for _, create := range []bool{false, true} {
		t.Run(fmt.Sprintf("create=%t", create), func(t *testing.T) {
			action := triageAction()
			action.LLM.Apply = dataentryconfig.LLMApplyQueue
			reply := `{"set":{"priority":"high"},"relate":{"affects":["CON-1"]}}`
			if create {
				action.LLM.Outputs = dataentryconfig.LLMOutputs{Create: []dataentryconfig.LLMCreateOutput{{
					Type: "concept", Relation: "affects", Properties: []string{"title", "area"}, Max: 2,
				}}}
				reply = `{"set":{},"relate":{},"create":{"affects":[{"title":"Tokens","area":null}]}}`
			}
			a := newAutoLLMApp(t, reply, []string{"concept"}, action)
			f := wireFieldProposals(t, a)
			rec := postAction(principalCtx("alice"), t, a.app, a.decl, "triage", `{"entity_id":"TKT-1"}`)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.NotContains(t, rec.Body.String(), "Tokens")
			var list v1.ChangesetList
			require.NoError(t, json.Unmarshal(f.get(t, "alice", ownLLMChangesetsPath, writemode.Live).Body.Bytes(), &list))
			require.Len(t, list.Changesets, 1)
			id := list.Changesets[0].ID
			cs, err := a.kept.Get(t.Context(), id, time.Now())
			require.NoError(t, err)
			require.Len(t, cs.Ops, 2)
			edge := cs.Ops[1].Relation
			require.NotNil(t, edge)
			require.Equal(t, "TKT-1", edge.From.ID)
			require.Equal(t, "affects", edge.Type)
			if create {
				require.NotEmpty(t, cs.Ops[0].Target.ID)
				require.Equal(t, cs.Ops[0].Target.ID, edge.To)
				require.Equal(t, cs.Ops[0].Seq, edge.ToOrigin)
				_, err = a.store.GetEntity(t.Context(), cs.Ops[0].Target)
				require.ErrorIs(t, err, store.ErrNotFound)
			} else {
				require.Equal(t, "CON-1", edge.To)
				row, readErr := a.store.GetEntity(t.Context(), edge.From)
				require.NoError(t, readErr)
				require.Equal(t, "low", row.Properties["priority"])
			}
			_, err = a.store.GetRelation(t.Context(), entity.RelationKey{From: "TKT-1", Type: "affects", To: edge.To})
			require.ErrorIs(t, err, store.ErrNotFound)
		})
	}
}

func TestQueuedDeniedLinkDiscardsCreate(t *testing.T) {
	action := triageAction()
	action.LLM.Apply = dataentryconfig.LLMApplyQueue
	action.LLM.Outputs = dataentryconfig.LLMOutputs{Create: []dataentryconfig.LLMCreateOutput{{
		Type: "concept", Relation: "affects", Properties: []string{"title", "area"}, Max: 2,
	}}}
	reply := `{"set":{},"relate":{},"create":{"affects":[{"title":"Tokens","area":null}]}}`
	a := newAutoLLMAppWith(t, reply, []string{"concept"}, action, func(p *acl.Policy) {
		role := p.Roles["triager"]
		role.Create = []string{"concept"}
		p.Roles["triager"] = role
	})
	f := wireFieldProposals(t, a)
	rec := postAction(principalCtx("alice"), t, a.app, a.decl, "triage", `{"entity_id":"TKT-1"}`)
	require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), "Tokens")
	var list v1.ChangesetList
	require.NoError(t, json.Unmarshal(f.get(t, "alice", ownLLMChangesetsPath, writemode.Live).Body.Bytes(), &list))
	require.Empty(t, list.Changesets)
}

type queuedLinkRecorder struct {
	queuedChanges
	keys []entity.RelationKey
}

func (r *queuedLinkRecorder) CreateEntity(context.Context, *entity.Entity, entity.CreateOptions) (*entity.CreateResult, error) {
	return &entity.CreateResult{Entity: &entity.Entity{ID: "B", Face: "review"}}, nil
}

func (r *queuedLinkRecorder) CreateRelation(_ context.Context, key entity.RelationKey, _ entity.RelationOptions) (*entity.Relation, error) {
	r.keys = append(r.keys, key)
	return &entity.Relation{}, nil
}

func TestQueuedRelationTails(t *testing.T) {
	r := new(queuedLinkRecorder)
	proposal := &actionproposal.Proposal{
		Entity: "A@draft",
		Relate: []actionproposal.Relation{{Relation: "related", To: "C"}},
		Create: []actionproposal.NewEntity{{Relation: "out", Outgoing: true}, {Relation: "in"}},
	}
	require.Error(t, queueProposal(t.Context(), r, proposal, entity.Ref{}))
	require.Error(t, queueProposal(t.Context(), r, proposal, entity.Ref{ID: "A", Face: "other"}))
	require.Empty(t, r.keys)
	require.NoError(t, queueProposal(t.Context(), r, proposal, entity.Ref{ID: "A", Face: "draft"}))
	require.Equal(t, []entity.RelationKey{
		{From: "A", FromFace: "draft", Type: "related", To: "C"},
		{From: "A", FromFace: "draft", Type: "out", To: "B"},
		{From: "B", FromFace: "review", Type: "in", To: "A"},
	}, r.keys)
}
