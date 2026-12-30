package proposer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/affordances"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/transitions"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// changeRename names a refused rename in the audit log; it is no kind of op.
const changeRename entitymanager.ChangeKind = "rename"

// ruleKindProposal is the rule kind of a refusal that is not one of the ACL, and
// the class constants are rule ids that several places give.
const (
	ruleKindProposal = "proposal"
	classClosed      = "closed"
	classInvalid     = "invalid"
	classLimit       = "limit"
	classNotFound    = "not-found"
	classTooLarge    = "too-large"
)

const expectationUnsupported = "a proposal cannot depend on a version of the entity; leave the expected version out. " +
	"The reviewer sees what changed in the meantime"

// RefusedError reports a change that was not proposed, for another reason than
// the checks of an ordinary write. Reason says in plain language what to do,
// and holds no stored value. Err is the cause, when there is one. It can hold
// details for the log, so it is not part of the text.
type RefusedError struct {
	Reason string
	Err    error

	// class names the refusal in the audit log. It is empty for a failure of
	// the server, which is logged and not a refusal.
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

// failed logs err and returns the refusal that hides its text. It logs nothing
// when the caller went away. The ctx of [cleanupCtx] is never canceled, so what
// goes wrong there is always logged.
func failed(ctx context.Context, reason string, err error) error {
	if !errors.Is(ctx.Err(), context.Canceled) {
		slog.ErrorContext(ctx, "proposer: "+reason, "error", err)
	}
	return &RefusedError{Reason: reason, Err: err}
}

// errMoved reports a stored op whose row is gone, or no longer holds what the op
// copied from it.
var errMoved = errors.New("proposer: the row of the op changed")

const (
	reasonNotFound = "you have no proposal with this id, or it has expired; start a new one"
	reasonClosed   = "this proposal is no longer open for changes; start a new one"
	reasonWaiting  = "too many of your proposals wait for review; ask a person to review them, " +
		"or withdraw those that were not submitted, and try again"
	reasonStoreFull = "the server holds too many proposals; ask a person to review some, and try again later"
	reasonFull      = "this proposal is full; submit it and propose the rest in a new one"
	reasonServer    = "the server could not store the proposal; look at what it holds before you try again"
	reasonMoved     = "what this proposal changes was changed, replaced or deleted in the meantime; nothing was " +
		"proposed, so read it again and try again"
	reasonBusy = "other changes came in at the same time; nothing was proposed, so try again"
)

// explain turns an error of the proposal store into one for the caller. full
// is the reason to give for [proposals.ErrLimit].
func explain(ctx context.Context, err error, full string) error {
	var reason, class string
	switch {
	case err == nil:
		return nil
	case errors.Is(err, proposals.ErrNotFound):
		reason, class = reasonNotFound, classNotFound
	case errors.Is(err, proposals.ErrConflict):
		reason, class = reasonClosed, classClosed
	case errors.Is(err, proposals.ErrLimit):
		reason, class = full, classLimit
	case errors.Is(err, proposals.ErrFull):
		reason, class = reasonStoreFull, "store-full"
	case errors.Is(err, proposals.ErrIDTaken), errors.Is(err, proposals.ErrChanged):
		reason, class = reasonBusy, "busy"
	case errors.Is(err, errMoved):
		reason, class = reasonMoved, "changed"
	default:
		return failed(ctx, reasonServer, err)
	}
	return &RefusedError{Reason: reason, Err: err, class: class}
}

// recordRefusal writes the denied-write record of a refused proposal. It names
// what was attempted and the class of the refusal, and no values. A failure of
// the server and a ctx that was canceled refused nothing. Such a failure goes
// to the log, unless [failed] wrote it there already.
func (w *Writer) recordRefusal(ctx context.Context, subject *audit.Subject, attempted string, err error) {
	summary := refusalSummary(err)
	if summary == "" {
		if logged := new(RefusedError); !errors.As(err, &logged) {
			_ = failed(ctx, "a change could not be checked", err)
		}
		return
	}
	recordDenied(ctx, w.deps.Audit, w.deps.Clock, subject, attempted, summary)
}

func recordDenied(
	ctx context.Context, sink audit.Audit, clock Clock, subject *audit.Subject, attempted, summary string,
) {
	if ctx.Err() != nil {
		return
	}
	sink.Record(audit.Stamp(ctx, audit.Record{
		Time: clock.Now().UTC().Truncate(time.Microsecond), Op: audit.OpDeniedWrite, Subject: subject,
		Principal: principal.From(ctx), TriggeredBy: audit.TriggeredByFrom(ctx), AssertedBy: audit.AssertedByFrom(ctx),
		Summary: summary + " attempted propose:" + attempted,
	}))
}

// recordOp is recordRefusal for one op.
func (w *Writer) recordOp(ctx context.Context, op entitymanager.ChangeOp, err error) {
	w.recordRefusal(ctx, subjectOf(op), string(op.Kind), err)
}

// recordChangeset is recordRefusal for a call about a whole changeset.
func (w *Writer) recordChangeset(ctx context.Context, id, attempted string, err error) {
	w.recordRefusal(ctx, &audit.Subject{Kind: "proposal", ID: cleanText(id, proposals.MaxLabelRunes)}, attempted, err)
}

// refusalSummary says which rule gave err: for a field as the record of a live
// write does, which names the field. It is empty for what is no refusal.
func refusalSummary(err error) string {
	var field *affordances.FieldWriteError
	if errors.As(err, &field) {
		return field.AuditSummary()
	}
	kind, id := refusalRule(err)
	if id == "" && kind == ruleKindProposal {
		return ""
	}
	return fmt.Sprintf("denied: proposal refused (rule_kind=%s rule_id=%s)", kind, id)
}

// refusals are the errors of the planner that refuse a change, with the class
// of each. An error that is neither here nor a type that [refusalRule] knows is
// a failure, such as one of the database. TestRefusals_Complete fails for an
// error of the entity manager that is not classed.
var refusals = []struct {
	err   error
	class string
}{
	{acl.ErrForbidden, "forbidden"},
	{entity.ErrHasRelations, "has-relations"},
	{entitymanager.ErrEntityNotFound, classNotFound},
	{entitymanager.ErrRelationNotFound, classNotFound},
	{store.ErrNotFound, classNotFound},
	{entitymanager.ErrEntityAlreadyExists, "exists"},
	{entity.ErrRelationAlreadyExists, "exists"},
	{entitymanager.ErrFaceRequired, classInvalid},
	{entitymanager.ErrRelationFaceRequired, classInvalid},
	{entitymanager.ErrFaceNotDeclared, classInvalid},
	{entitymanager.ErrCustomIDNotAllowed, classInvalid},
	{entitymanager.ErrTypeImmutable, classInvalid},
	{entitymanager.ErrFaceImmutable, classInvalid},
	{entitymanager.ErrRelationNotOrderable, classInvalid},
	{entitymanager.ErrInvalidOrderPosition, classInvalid},
	{entitymanager.ErrOrderRefNotSibling, classInvalid},
	{entity.ErrCardinalityExceeded, "cardinality"},
	{entitymanager.ErrOwningRule, "owning"},
	{entitymanager.ErrRelationTriggerCheck, "trigger"},
	{entitymanager.ErrTriggerDepthExceeded, "trigger"},
	{entitymanager.ErrRowOp, classInvalid},
	{entity.ErrRowOpsShape, classInvalid},
	{transitions.ErrIllegalTransition, "transition"},
	{transitions.ErrIllegalEntry, "transition"},
	{transitions.ErrPreconditionFailed, "transition"},
}

// refusalRule returns the rule that gave err, and an empty id when err is no
// refusal.
func refusalRule(err error) (kind, id string) {
	var forbidden *acl.ForbiddenError
	var refused *RefusedError
	var invalid *entitymanager.ValidationError
	var clash *entitymanager.PlanRefusedError
	var computed *entitymanager.ComputedWriteError
	var file *entitymanager.FileWriteError
	var edge *entitymanager.InvalidRelationError
	var anchored *entitymanager.AnchorBlockedError
	kind = ruleKindProposal
	switch {
	case errors.As(err, &forbidden):
		return forbidden.Decision.RuleKind, forbidden.Decision.RuleID
	case errors.As(err, &refused):
		return kind, refused.class
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return kind, ""
	case errors.As(err, &invalid), errors.As(err, &computed), errors.As(err, &file), errors.As(err, &edge):
		return kind, classInvalid
	case errors.As(err, &clash):
		return kind, "earlier-change"
	case errors.As(err, &anchored):
		return kind, "channel-attached"
	}
	for _, known := range refusals {
		if errors.Is(err, known.err) {
			return kind, known.class
		}
	}
	switch entitymanager.ClassifyCreateError(err) {
	case entitymanager.CreateErrForbidden:
		return kind, "forbidden"
	case entitymanager.CreateErrConflict, entitymanager.CreateErrFace, entitymanager.CreateErrInvalid:
		return kind, classInvalid
	case entitymanager.CreateErrUnknown:
	}
	return kind, ""
}

// subjectOf names the row of op. The caller chose every part of it, and a
// refusal can come before anything checked them, so they are cleaned and cut.
func subjectOf(op entitymanager.ChangeOp) *audit.Subject {
	label := func(s string) string { return cleanText(s, proposals.MaxLabelRunes) }
	id := func(s string) string { return cleanText(s, maxIDBytes) }
	if r := op.Relation; r != (entity.RelationKey{}) {
		return &audit.Subject{
			Kind: "relation", RelationType: label(r.Type), FromID: id(r.From), FromFace: label(string(r.FromFace)),
			ToID: id(r.To),
		}
	}
	return &audit.Subject{Kind: "entity", Type: label(op.Type), ID: id(op.Ref.ID), Face: label(string(op.Ref.Face))}
}
