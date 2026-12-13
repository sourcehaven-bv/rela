package proposer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// changeRename names a refused rename in the audit log; it is no kind of op.
const changeRename entitymanager.ChangeKind = "rename"

const expectationUnsupported = "a proposal cannot depend on a version of the entity; leave the expected version out. " +
	"The reviewer sees what changed in the meantime"

// RefusedError reports a change that was not proposed, for another reason than
// the checks of an ordinary write. Reason says in plain language what to do,
// and holds no stored value. Err is the cause, when there is one. It can hold
// details for the log, so it is not part of the text.
type RefusedError struct {
	Reason string
	Err    error

	class string
}

func (e *RefusedError) Error() string { return e.Reason }

// Unwrap returns the cause.
func (e *RefusedError) Unwrap() error { return e.Err }

// AlreadyProposedError reports a run whose changes an earlier attempt already
// submitted. There is nothing left to do.
type AlreadyProposedError struct{ Changeset string }

func (e *AlreadyProposedError) Error() string {
	return "an earlier attempt of this run already submitted its changes as proposal " + e.Changeset
}

// failed logs err and returns the refusal that hides its text.
func failed(ctx context.Context, reason string, err error) error {
	if ctx.Err() == nil {
		slog.ErrorContext(ctx, "proposer: "+reason, "error", err)
	}
	return &RefusedError{Reason: reason, Err: err}
}

const (
	reasonNotFound = "you have no proposal with this id, or it has expired; start a new one"
	reasonClosed   = "this proposal is no longer open for changes; start a new one"
	reasonWaiting  = "too many of your proposals wait for review; ask a person to review them, " +
		"or withdraw those that were not submitted, and try again"
	reasonStoreFull = "the server holds too many proposals; ask a person to review some, and try again later"
	reasonFull      = "this proposal is full; submit it and propose the rest in a new one"
	reasonServer    = "the server could not store the proposal; look at what it holds before you try again"
	reasonBusy      = "other changes came in at the same time; nothing was proposed, so try again"
)

// explain turns an error of the proposal store into one for the caller. full
// is the reason to give for [proposals.ErrLimit].
func explain(ctx context.Context, err error, full string) error {
	var reason string
	switch {
	case err == nil:
		return nil
	case errors.Is(err, proposals.ErrNotFound):
		reason = reasonNotFound
	case errors.Is(err, proposals.ErrConflict):
		reason = reasonClosed
	case errors.Is(err, proposals.ErrLimit):
		reason = full
	case errors.Is(err, proposals.ErrFull):
		reason = reasonStoreFull
	case errors.Is(err, proposals.ErrIDTaken), errors.Is(err, proposals.ErrChanged):
		reason = reasonBusy
	default:
		return failed(ctx, reasonServer, err)
	}
	return &RefusedError{Reason: reason, Err: err}
}

// recordRefusal writes the denied-write record of a refused proposal. It names
// what was attempted and the class of the refusal, and no values. A ctx that
// was canceled refused nothing.
func (w *Writer) recordRefusal(ctx context.Context, op entitymanager.ChangeOp, err error) {
	if ctx.Err() != nil {
		return
	}
	kind, id := refusalRule(err)
	w.deps.Audit.Record(audit.Stamp(ctx, audit.Record{
		Time: w.deps.Clock.Now().UTC().Truncate(time.Microsecond), Op: audit.OpDeniedWrite, Subject: subjectOf(op),
		Principal: principal.From(ctx), TriggeredBy: audit.TriggeredByFrom(ctx), AssertedBy: audit.AssertedByFrom(ctx),
		Summary: fmt.Sprintf("denied: proposal refused (rule_kind=%s rule_id=%s) attempted propose:%s", kind, id, op.Kind),
	}))
}

func refusalRule(err error) (kind, id string) {
	var forbidden *acl.ForbiddenError
	var refused *RefusedError
	var invalid *entitymanager.ValidationError
	var clash *entitymanager.PlanRefusedError
	var missing interface{ EntityNotFound() bool }
	kind = "proposal"
	switch {
	case errors.As(err, &forbidden):
		return forbidden.Decision.RuleKind, forbidden.Decision.RuleID
	case errors.Is(err, acl.ErrForbidden):
		return kind, "forbidden"
	case errors.Is(err, entity.ErrHasRelations):
		return kind, "has-relations"
	case errors.As(err, &refused):
		return kind, refused.class
	case errors.As(err, &invalid):
		return kind, "invalid"
	case errors.As(err, &clash):
		return kind, "earlier-change"
	case errors.As(err, &missing):
		return kind, "not-found"
	}
	return kind, "refused"
}

func subjectOf(op entitymanager.ChangeOp) *audit.Subject {
	if op.Relation != (entity.RelationKey{}) {
		return &audit.Subject{
			Kind: "relation", RelationType: op.Relation.Type, FromID: op.Relation.From,
			FromFace: string(op.Relation.FromFace), ToID: op.Relation.To,
		}
	}
	return &audit.Subject{Kind: "entity", Type: op.Type, ID: op.Ref.ID, Face: string(op.Ref.Face)}
}
