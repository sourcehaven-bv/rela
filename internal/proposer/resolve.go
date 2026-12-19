package proposer

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// ResolutionChecker judges a reviewer's resolution against the stored row and
// returns the raw version it holds. [entitymanager.Changesets] implements it.
type ResolutionChecker interface {
	CheckResolution(ctx context.Context, ref entity.Ref, property, validator string) (string, error)
}

// ReviewStore is what a [Reviewer] uses of [proposals.Store].
type ReviewStore interface {
	Get(ctx context.Context, id string, now time.Time) (proposals.Changeset, error)
	ResolveOp(
		ctx context.Context, id string, seq int, revision int64, r proposals.Resolution, now time.Time,
	) (proposals.Changeset, error)
}

// ReviewDeps are the collaborators of a [Reviewer]. Every field is required.
type ReviewDeps struct {
	Checker ResolutionChecker
	Store   ReviewStore
	Clock   Clock
}

// Reviewer records what the reviewer on ctx decides about a submitted
// changeset. The rights are judged by the entity manager on the bound request,
// so a transport cannot skip them.
type Reviewer struct{ deps ReviewDeps }

// NewReviewer returns a Reviewer.
//
// Nil: rejected for every field of deps.
func NewReviewer(deps ReviewDeps) (*Reviewer, error) {
	switch {
	case deps.Checker == nil:
		return nil, errors.New("proposer: NewReviewer: Checker is required")
	case deps.Store == nil:
		return nil, errors.New("proposer: NewReviewer: Store is required")
	case deps.Clock == nil:
		return nil, errors.New("proposer: NewReviewer: Clock is required")
	}
	return &Reviewer{deps: deps}, nil
}

// ResolveRequest is a reviewer's choice about one conflict of a pending
// patch. Revision is the revision of the changeset the reviewer saw, and
// Validator the [entitymanager.RowCheck] version of the row. An empty
// Property is the body; Hunk is a 1-based hunk of it, or 0 for the whole.
type ResolveRequest struct {
	Changeset string
	Revision  int64
	Seq       int
	Property  string
	Hunk      int
	Choice    proposals.Choice
	Validator string
}

// Resolve records the choice of the reviewer on ctx. It refuses proposal mode,
// a reviewer who may not update the row or read the property, a row that
// changed since the reviewer checked it, and a changeset that changed since
// the reviewer saw it. It returns nothing that the store holds: the raw
// version of the row stays on the server.
func (r *Reviewer) Resolve(ctx context.Context, req ResolveRequest) error {
	p := principal.From(ctx)
	if err := checkPrincipal(p); err != nil {
		return err
	}
	if proposals.CheckID(req.Changeset) != nil {
		return explainReview(ctx, proposals.ErrNotFound)
	}
	now := r.deps.Clock.Now()
	cs, err := r.deps.Store.Get(ctx, req.Changeset, now)
	if err != nil {
		return explainReview(ctx, err)
	}
	i := slices.IndexFunc(cs.Ops, func(op proposals.Op) bool { return op.Seq == req.Seq })
	if i < 0 || cs.Ops[i].Kind != proposals.OpPatch || cs.Ops[i].Erased {
		return &RefusedError{Reason: "only a pending change of an entity's values has conflicts to resolve",
			class: classInvalid}
	}
	version, err := r.deps.Checker.CheckResolution(ctx, cs.Ops[i].Target, req.Property, req.Validator)
	if errors.Is(err, entitymanager.ErrEntityNotFound) {
		return &RefusedError{Reason: "the entity of this change does not exist or cannot be read", Err: entitymanager.ErrEntityNotFound,
			class: classNotFound}
	}
	if err != nil {
		return err
	}
	_, err = r.deps.Store.ResolveOp(ctx, req.Changeset, req.Seq, req.Revision, proposals.Resolution{
		Property: req.Property, Hunk: req.Hunk, Choice: req.Choice, Version: version, By: p.User,
	}, now)
	return explainReview(ctx, err)
}

// explainReview turns an error of the proposal store into one for a reviewer.
func explainReview(ctx context.Context, err error) error {
	var reason, class string
	switch {
	case err == nil:
		return nil
	case errors.Is(err, proposals.ErrNotFound):
		reason, class = "this proposal does not exist or has expired", classNotFound
	case errors.Is(err, proposals.ErrConflict):
		reason, class = "this change is no longer waiting for review", classClosed
	case errors.Is(err, proposals.ErrChanged):
		reason, class = "the proposal changed since you looked at it; look at it again", "busy"
	case errors.Is(err, proposals.ErrInvalid):
		reason, class = "this is not a conflict that can be resolved this way", classInvalid
	default:
		return failed(ctx, "the resolution could not be stored; try again later", err)
	}
	return &RefusedError{Reason: reason, Err: err, class: class}
}
