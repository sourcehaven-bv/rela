package proposer

import (
	"context"
	"errors"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/access"
	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

var ErrSummaryDenied = errors.New("reviewing changesets requires " + acl.PermProposalsReview)

type ReviewRows interface {
	RowReader
	AdmitsCandidate(context.Context, string, entity.Face) bool
}

type ReviewSummary struct {
	ID      string
	Changes []Change
	Hidden  int
}

// ReviewSummary shows only operation metadata. Candidate-only rows require
// unconditional read access on that face because the header reader cannot
// evaluate conditions against a row that has not been persisted.
// Nil: a reader is required.
func (c *Closer) ReviewSummary(ctx context.Context, rows ReviewRows, id string) (ReviewSummary, error) {
	who, ok := principal.Stamped(ctx)
	if !ok || checkPrincipal(who) != nil || (!access.ModeOf(c.deps.Policy).RefusesWrites() && !c.permitted(ctx)) {
		return ReviewSummary{}, ErrSummaryDenied
	}
	if rows == nil {
		return ReviewSummary{}, errors.New("review summary requires a reader")
	}
	if proposals.CheckID(id) != nil {
		return ReviewSummary{}, proposals.ErrNotFound
	}
	now := c.deps.Clock.Now()
	cs, err := c.deps.Store.Get(ctx, id, now)
	if err != nil {
		return ReviewSummary{}, err
	}
	if cs.ID != id {
		return ReviewSummary{}, proposals.ErrNotFound
	}
	switch cs.Status {
	case proposals.StatusSubmitted, proposals.StatusAccepted, proposals.StatusRejected,
		proposals.StatusPartial, proposals.StatusStale:
	default:
		return ReviewSummary{}, proposals.ErrNotFound
	}
	return reviewOps(ctx, c.deps.Policy, rows, cs, now)
}

func reviewOps(
	ctx context.Context, policy acl.ACL, rows ReviewRows, cs proposals.Changeset, now time.Time,
) (ReviewSummary, error) {
	ends := proposals.Ends(cs.Ops)
	var refs []entity.Ref
	unique := map[entity.Ref]bool{}
	for _, ref := range lookups(ends) {
		if !unique[ref] {
			refs = append(refs, ref)
			unique[ref] = true
		}
	}
	found, err := rows.ResolveHeadersErr(ctx, refs)
	if err != nil {
		return ReviewSummary{}, err
	}
	seen := make(map[entity.Ref]bool, len(found))
	for ref, h := range found {
		seen[ref] = h.Served()
	}
	creates := make(map[int]bool)
	for _, op := range cs.Ops {
		if op.Kind == proposals.OpCreate && !op.Erased && !op.TargetErased {
			creates[op.Seq] = rows.AdmitsCandidate(ctx, op.Type, op.Target.Face) && reviewableCreate(ctx, policy, op)
		}
	}
	result := ReviewSummary{ID: cs.ID}
	for i, op := range cs.Ops {
		if !reviewable(op, ends[i], seen, creates) {
			result.Hidden++
			continue
		}
		change := operationSummary(op, ends[i], seen)
		change.State = op.EffectiveState(now)
		result.Changes = append(result.Changes, change)
	}
	if len(result.Changes) == 0 {
		return ReviewSummary{}, proposals.ErrNotFound
	}
	return result, nil
}

func reviewableCreate(ctx context.Context, policy acl.ACL, op proposals.Op) bool {
	subject := acl.NewEntitySubject(op.Type, op.Target.ID, op.Target.Face)
	if !policy.AuthorizeWrite(ctx, acl.WriteRequest{Op: acl.OpCreate, Subject: subject}).Allow {
		return false
	}
	if d, ok := policy.(*acl.Declarative); ok {
		all, err := d.ReadsEveryRow(ctx, op.Type, op.Target.Face)
		return err == nil && all
	}
	return true
}

func reviewable(op proposals.Op, ends []proposals.End, seen map[entity.Ref]bool, creates map[int]bool) bool {
	if op.Erased || op.TargetErased {
		return false
	}
	if op.Kind == proposals.OpCreate && !creates[op.Seq] {
		return false
	}
	for i, end := range ends {
		if !available(end, seen) {
			return false
		}

		origin := op.Origin
		switch {
		case op.Kind == proposals.OpCreate:
			origin = op.Seq
		case op.Relation != nil && i == 0:
			origin = op.Relation.FromOrigin
		case op.Relation != nil:
			origin = op.Relation.ToOrigin
		}
		if (origin != 0 || end.Own) && !creates[origin] {
			return false
		}
	}
	return true
}
