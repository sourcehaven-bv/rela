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

type queuedChanges interface {
	PatchEntity(context.Context, string, entity.Patch) (*entity.UpdateResult, error)
	CreateEntity(context.Context, *entity.Entity, entity.CreateOptions) (*entity.CreateResult, error)
	CreateRelation(context.Context, entity.RelationKey, entity.RelationOptions) (*entity.Relation, error)
}

type fieldProposer interface {
	queuedChanges
	OpenRun(context.Context, string, string) (*proposer.Session, error)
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
	subject *entity.Entity, resp *script.ActionResponse, fail *opFailure) (*script.ActionResponse, *opFailure) {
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
	var source entity.Ref
	if subject != nil {
		source = subject.Ref()
	}
	sum, err := queueSuggestions(ctx, o.h.llmProposals, session, rows, source)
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

func queueSuggestions(ctx context.Context, w fieldProposer, session *proposer.Session,
	rows []*actionproposal.Proposal, source entity.Ref) (proposer.Summary, error) {
	call, _ := proposer.WithSession(ctx, session)
	for _, p := range rows {
		if p.IsEmpty() {
			continue
		}
		if err := queueProposal(call, w, p, source); err != nil {
			return proposer.Summary{}, err
		}
	}
	return w.Finish(ctx, session)
}

func proposalProperties(values []actionproposal.Value) (map[string]any, error) {
	props := make(map[string]any, len(values))
	for _, v := range values {
		var value any
		if err := json.Unmarshal(v.Proposed, &value); err != nil {
			return nil, err
		}
		props[v.Property] = value
	}
	return props, nil
}

func queueProposal(ctx context.Context, w queuedChanges, p *actionproposal.Proposal, source entity.Ref) error {
	if (len(p.Relate) > 0 || len(p.Create) > 0) && (source.ID == "" || source.String() != p.Entity) {
		return errors.New("linked proposal requires the bound action subject")
	}
	if len(p.Set) > 0 {
		props, decodeErr := proposalProperties(p.Set)
		if decodeErr != nil {
			return decodeErr
		}
		if _, patchErr := w.PatchEntity(ctx, p.Entity, entity.Patch{Properties: props}); patchErr != nil {
			return patchErr
		}
	}
	for _, r := range p.Relate {
		if err := queueLink(ctx, w, source, r.Relation, r.To); err != nil {
			return err
		}
	}
	for _, c := range p.Create {
		if err := queueNewRecord(ctx, w, source, c); err != nil {
			return err
		}
	}
	return nil
}

func queueNewRecord(ctx context.Context, w queuedChanges, source entity.Ref, c actionproposal.NewEntity) error {
	props, err := proposalProperties(c.Properties)
	if err != nil {
		return err
	}
	candidate := &entity.Entity{Type: c.Type, Properties: props}
	created, err := w.CreateEntity(ctx, candidate, entity.CreateOptions{})
	if err != nil {
		return err
	}
	if c.Outgoing {
		return queueLink(ctx, w, source, c.Relation, created.Entity.ID)
	}
	return queueLink(ctx, w, created.Entity.Ref(), c.Relation, source.ID)
}

func queueLink(ctx context.Context, w queuedChanges, from entity.Ref, relation, to string) error {
	key := entity.RelationKey{From: from.ID, FromFace: from.Face, Type: relation, To: to}
	_, err := w.CreateRelation(ctx, key, entity.RelationOptions{})
	return err
}
