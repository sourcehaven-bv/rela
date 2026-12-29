package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Sourcehaven-BV/rela/internal/actionproposal"
	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/proposer"
	"github.com/Sourcehaven-BV/rela/internal/script"
)

const (
	ownLLMChangesetsPath = changesetsPath + "/llm"
	fieldProposalSource  = "llm"
)

type fieldProposer interface {
	OpenRun(context.Context, string, string) (*proposer.Session, error)
	PatchEntity(context.Context, string, entity.Patch) (*entity.UpdateResult, error)
	Finish(context.Context, *proposer.Session) (proposer.Summary, error)
}

// SetFieldProposer wires the buffered proposer before serving requests.
// Nil: rejected. Leave unwired when the project has no proposal store.
func SetFieldProposer(a *App, w *proposer.Writer) error {
	if a == nil || a.write == nil || w == nil {
		return errors.New("field proposals require an app and writer")
	}
	a.write.llmProposals = w
	return nil
}

func (o actionOps) startFieldAction(
	ctx context.Context, action dataentryconfig.Action,
) (*proposer.Session, *opFailure) {
	if action.LLM == nil || action.LLM.Apply != dataentryconfig.LLMApplyQueue {
		return nil, nil
	}
	w := o.h.llmProposals
	if w == nil {
		return nil, failV1(http.StatusServiceUnavailable, "proposals_unavailable", "No proposal store is configured")
	}
	session, err := w.OpenRun(ctx, fieldProposalSource, proposer.RunChangesetID(rand.Text()))
	switch {
	case err == nil:
		return session, nil
	case errors.Is(err, proposer.ErrNoPrincipal):
		return nil, failV1(http.StatusForbidden, "no_identity", "Changesets need a signed-in user")
	case errors.Is(err, proposals.ErrLimit):
		return nil, failV1(http.StatusTooManyRequests, "proposals_full", "The proposal queue is full")
	default:
		f := failV1(http.StatusServiceUnavailable, "proposals_unavailable", "Could not open a changeset")
		f.cause = err
		return nil, f
	}
}

func (o actionOps) finishFieldAction(ctx context.Context, session *proposer.Session,
	resp *script.ActionResponse, fail *opFailure) (*script.ActionResponse, *opFailure) {
	if fail != nil || session == nil {
		return resp, fail
	}
	suffix := ""
	rows := []*actionproposal.Proposal{resp.Proposal}
	if batch := resp.Batch; batch != nil {
		if len(batch.Failed) > 0 {
			return nil, failV1(http.StatusUnprocessableEntity, "proposal_incomplete",
				"One or more AI replies were invalid. No changes were queued.")
		}
		rows = batch.Proposals
		if batch.Skipped > 0 {
			suffix = fmt.Sprintf(" Skipped %d.", batch.Skipped)
		}
	}
	sum, err := queueFields(ctx, o.h.llmProposals, session, rows)
	if err != nil {
		f := failV1(http.StatusUnprocessableEntity, "proposal_failed", "The changeset could not be submitted")
		f.cause = err
		return nil, f
	}
	if sum.ID == "" {
		return &script.ActionResponse{Message: "No changes to queue." + suffix, MessageType: "info"}, nil
	}
	return &script.ActionResponse{Message: fmt.Sprintf("Submitted changeset %s (%d changes).", sum.ID, sum.Changes) + suffix,
		MessageType: "success"}, nil
}

func queueFields(ctx context.Context, w fieldProposer, session *proposer.Session,
	rows []*actionproposal.Proposal) (proposer.Summary, error) {
	call, _ := proposer.WithSession(ctx, session)
	for _, p := range rows {
		if p.IsEmpty() {
			continue
		}
		if len(p.Relate) > 0 || len(p.Create) > 0 {
			return proposer.Summary{}, errors.New("only field changes can be queued")
		}
		props := make(map[string]any, len(p.Set))
		for _, v := range p.Set {
			var value any
			if decodeErr := json.Unmarshal(v.Proposed, &value); decodeErr != nil {
				return proposer.Summary{}, decodeErr
			}
			props[v.Property] = value
		}
		if _, patchErr := w.PatchEntity(call, p.Entity, entity.Patch{Properties: props}); patchErr != nil {
			return proposer.Summary{}, patchErr
		}
	}
	return w.Finish(ctx, session)
}
