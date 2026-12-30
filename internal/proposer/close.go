package proposer

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/access"
	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
	"github.com/Sourcehaven-BV/rela/internal/writemode"
)

var ErrReviewDenied = errors.New("closing changesets requires " + acl.PermProposalsReview)

type CloseStore interface {
	Get(context.Context, string, time.Time) (proposals.Changeset, error)
	RejectOps(context.Context, string, []int, string, time.Time, time.Time) (proposals.Changeset, error)
}

type CloseDeps struct {
	Store  CloseStore
	Policy acl.ACL
	Clock  Clock
	Audit  audit.Audit
}

type Closer struct{ deps CloseDeps }

// NewCloser builds a changeset-wide reviewer decision.
// Nil: rejected for every collaborator.
func NewCloser(d CloseDeps) (*Closer, error) {
	if d.Store == nil || d.Policy == nil || d.Clock == nil || d.Audit == nil {
		return nil, errors.New("closing changesets requires a store, policy, clock and audit trail")
	}
	return &Closer{deps: d}, nil
}

func (c *Closer) permitted(ctx context.Context) bool {
	mode := access.ModeOf(c.deps.Policy)
	var holder *acl.Request
	if mode.PolicyConfigured() {
		policy, ok := c.deps.Policy.(*acl.Declarative)
		if !ok || policy == nil {
			return false
		}
		req, err := policy.RequestFrom(ctx)
		if err != nil || req.UnmatchedVerified() {
			return false
		}
		holder = req
	}
	return mode.PermitsProjectWrite(ctx, holder, acl.PermProposalsReview)
}

// Close rejects every pending op, including hidden and erased targets, in one
// store decision. It keeps the original expiry. An active claim blocks closure.
// A lapsed claim on a non-erased op needs takeover before it can be rejected.
func (c *Closer) Close(ctx context.Context, id string) (int, error) {
	if err := writemode.Refuse(ctx, audit.OpCloseProposal); err != nil {
		c.deps.Audit.Record(audit.WriteModeRefusal(ctx, audit.OpCloseProposal))
		return 0, err
	}
	who, ok := principal.Stamped(ctx)
	if !ok || checkPrincipal(who) != nil || !c.permitted(ctx) {
		return 0, c.deny(ctx, id)
	}
	if proposals.CheckID(id) != nil {
		return 0, proposals.ErrNotFound
	}
	now := c.deps.Clock.Now()
	cs, err := c.deps.Store.Get(ctx, id, now)
	if err != nil {
		return 0, err
	}
	if cs.ID != id || cs.Proposer.Identity == "" {
		slog.ErrorContext(ctx, "refusing to close a changeset without attribution")
		return 0, errors.New("missing changeset attribution")
	}
	if cs.Status == proposals.StatusOpen || cs.Status == proposals.StatusWithdrawn {
		return 0, proposals.ErrNotFound
	}
	if cs.Status != proposals.StatusSubmitted {
		return 0, proposals.ErrConflict
	}
	return c.rejectPending(ctx, who, cs, now)
}

func (c *Closer) rejectPending(
	ctx context.Context, who principal.Principal, cs proposals.Changeset, now time.Time,
) (int, error) {
	var seqs []int
	var kinds []string
	for _, op := range cs.Ops {
		switch op.EffectiveState(now) {
		case proposals.OpAccepted, proposals.OpRejected, proposals.OpStale:
			continue
		case proposals.OpApplying:
			return 0, proposals.ErrConflict
		case proposals.OpPending:
			seqs = append(seqs, op.Seq)
			kinds = append(kinds, fmt.Sprintf("%d:%s", op.Seq, op.Kind))
		}
	}
	if len(seqs) == 0 {
		return 0, proposals.ErrConflict
	}
	by := cleanText(who.User, proposals.MaxLabelRunes)
	if strings.TrimSpace(by) == "" {
		return 0, c.deny(ctx, cs.ID)
	}
	if _, err := c.deps.Store.RejectOps(ctx, cs.ID, seqs, by, cs.Expires, now); err != nil {
		return 0, err
	}
	ctx = audit.WithProposal(ctx, audit.Proposal{
		Changeset: cs.ID, Identity: cs.Proposer.Identity, User: cs.Proposer.User,
		Tool: cs.Proposer.Tool})
	c.deps.Audit.Record(audit.Stamp(ctx, audit.Record{Time: now.UTC(), Op: audit.OpCloseProposal,
		Subject: &audit.Subject{Kind: "proposal", ID: cs.ID}, Principal: who, Summary: strings.Join(kinds, ", "),
		TriggeredBy: audit.TriggeredByFrom(ctx), AssertedBy: audit.AssertedByFrom(ctx)}))
	return len(seqs), nil
}

func (c *Closer) deny(ctx context.Context, id string) error {
	subject := &audit.Subject{Kind: "proposal"}
	if proposals.CheckID(id) == nil {
		subject.ID = id
	}
	recordDenied(ctx, c.deps.Audit, c.deps.Clock, subject, audit.OpCloseProposal, refusalSummary(acl.ErrForbidden))
	return ErrReviewDenied
}
