package proposer

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// Summary is one of the caller's changesets, without its ops.
type Summary struct {
	ID      string
	Status  proposals.Status
	Created time.Time
	Expires time.Time
	// Changes is the number of ops.
	Changes int
}

// Change is one op of a changeset as its proposer may see it later. It holds
// no values, because those can be stored ones or a reviewer's edit.
type Change struct {
	Op         int
	Kind       string
	Type       string
	Target     string
	Properties []string
	Body       bool
	State      proposals.OpState
}

// The calls about a whole changeset, as the audit log names them.
const (
	attemptRun      = "run"
	attemptSubmit   = "submit"
	attemptWithdraw = "withdraw"
)

// OpenChangeset returns a stored session of the principal on ctx. source is
// the label of where the changes come from. With an empty id the session has a
// new changeset, which is stored with its first op. The transport chooses
// source; a client must not, because a schedule has room of its own. Otherwise id must be an
// open changeset of the same principal and source.
func (w *Writer) OpenChangeset(ctx context.Context, source, id string) (*Session, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return nil, err
	}
	if id == "" {
		if id, err = randomChangesetID(); err != nil {
			return nil, err
		}
		return newSession(newChangeset(id, p, source)), nil
	}
	cs, err := w.own(ctx, p, id)
	if err != nil {
		return nil, asRefusal(ctx, err)
	}
	if cs.Source != source {
		return nil, explain(ctx, proposals.ErrNotFound, "")
	}
	if cs.Status != proposals.StatusOpen {
		return nil, explain(ctx, proposals.ErrConflict, "")
	}
	s := newSession(cs)
	s.stored = true
	if err := s.adopt(cs); err != nil {
		return nil, failed(ctx, reasonServer, err)
	}
	return s, nil
}

// OpenRun returns a buffered session for one run of a script, for changeset id
// (see [RunChangesetID]). It returns an [AlreadyProposedError] when an earlier
// attempt of the run submitted its changes, and removes what an attempt that
// broke off left open.
//
// It fails when the proposer has no room for one more changeset, so that a
// script that cannot store its result does not start.
func (w *Writer) OpenRun(ctx context.Context, source, id string) (*Session, error) {
	s, err := w.openRun(ctx, source, id)
	var refused *RefusedError
	if errors.As(err, &refused) {
		w.recordChangeset(ctx, id, attemptRun, err)
	}
	return s, err
}

func (w *Writer) openRun(ctx context.Context, source, id string) (*Session, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return nil, err
	}
	cs, err := w.own(ctx, p, id)
	switch {
	case errors.Is(err, proposals.ErrNotFound):
	case err != nil:
		return nil, asRefusal(ctx, err)
	case cs.Status != proposals.StatusOpen:
		return nil, &AlreadyProposedError{Changeset: id}
	default:
		if err = w.deps.Store.Discard(ctx, id, p, cs.Source, w.deps.Clock.Now()); err != nil {
			return nil, explain(ctx, err, "")
		}
	}
	usage, err := w.deps.Store.Usage(ctx, p, source, w.deps.Clock.Now())
	if err != nil {
		return nil, explain(ctx, err, "")
	}
	if err := usage.Check(); err != nil {
		return nil, explain(ctx, err, reasonWaiting)
	}
	s := newSession(newChangeset(id, p, source))
	s.buffered = true
	return s, nil
}

func newChangeset(id string, p proposals.Proposer, source string) proposals.Changeset {
	return proposals.Changeset{ID: id, Proposer: p, Source: source, Status: proposals.StatusOpen}
}

// Finish ends a buffered session. When the script succeeded it stores the ops
// and submits them in one go, or fails and leaves nothing stored. Otherwise it
// drops them. It returns the submitted changeset, or the zero Summary when
// there is none. A second call does nothing.
//
// The work goes on when ctx is canceled, within a time limit.
func (w *Writer) Finish(ctx context.Context, s *Session, succeeded bool) (Summary, error) {
	if s == nil || !s.buffered {
		return Summary{}, errors.New("proposer: Finish: needs a buffered session")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return Summary{}, nil
	}
	s.finished = true
	stored, ops := s.cs.Ops, s.ops
	s.cs.Ops, s.ops = nil, nil
	if !succeeded || len(ops) == 0 {
		return Summary{}, nil
	}
	if _, err := s.ownerOn(ctx); err != nil {
		return Summary{}, err
	}
	cs, err := w.finish(ctx, s, stored, ops)
	if err != nil {
		w.recordChangeset(context.WithoutCancel(ctx), s.id, attemptRun, err)
		return Summary{}, err
	}
	return summarize(cs), nil
}

// finish stores and submits ops, or leaves nothing stored. What it finds
// submitted after a failure counts as done: another attempt of the run did it, or
// a connection broke after the last step.
func (w *Writer) finish(
	ctx context.Context, s *Session, stored []proposals.Op, ops []plannedOp,
) (proposals.Changeset, error) {
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	now := w.deps.Clock.Now()
	fresh := newChangeset(s.id, s.proposer, s.source)
	fresh.Expires = now.Add(runLifetime)
	fresh, err := w.deps.Store.Create(workCtx, fresh, now)
	created := err == nil
	if created {
		var cs proposals.Changeset
		if cs, err = w.submitOps(workCtx, fresh, stored, ops, now); err == nil {
			return cs, nil
		}
	} else {
		err = storeErr(err, reasonWaiting)
	}
	if have, ok := w.cleanUp(ctx, s, created); ok {
		return have, nil
	}
	return proposals.Changeset{}, asRefusal(workCtx, err)
}

// cleanUp removes the changeset of a run that failed, when this attempt created
// it. The work may have failed because its time was up, so each step here gets
// its own. It returns the changeset when it turns out to be submitted.
func (w *Writer) cleanUp(ctx context.Context, s *Session, created bool) (proposals.Changeset, bool) {
	var discardErr error
	if created {
		discardCtx, cancel := cleanupCtx(ctx)
		defer cancel()
		discardErr = w.deps.Store.Discard(discardCtx, s.id, s.proposer, s.source, w.deps.Clock.Now())
		if discardErr == nil || errors.Is(discardErr, proposals.ErrNotFound) {
			return proposals.Changeset{}, false
		}
	}
	readCtx, cancel := cleanupCtx(ctx)
	defer cancel()
	if have, ok := w.submitted(readCtx, s); ok {
		return have, true
	}
	if discardErr != nil {
		_ = failed(readCtx, "a run left a proposal that was not submitted; it expires by itself", discardErr)
	}
	return proposals.Changeset{}, false
}

// submitOps adds stored, the stored form of ops, to the empty cs and submits
// it. In between it checks every op again, see recheck, because a run can
// take long.
func (w *Writer) submitOps(
	ctx context.Context, cs proposals.Changeset, stored []proposals.Op, ops []plannedOp, now time.Time,
) (proposals.Changeset, error) {
	bare := slices.Clone(stored)
	for i := range bare {
		bare[i].Seq, bare[i].State = 0, ""
	}
	if _, err := w.deps.Store.Append(
		ctx, cs.ID, cs.Proposer, cs.Source, cs.Revision, bare, now,
	); err != nil {
		return proposals.Changeset{}, storeErr(err, reasonFull)
	}
	for i, op := range ops {
		if err := w.recheck(ctx, ops[:i], op, stored[i]); err != nil {
			return proposals.Changeset{}, err
		}
	}
	out, err := w.deps.Store.Transition(ctx, cs.ID, cs.Proposer, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, now.Add(SubmittedLifetime), now)
	return out, storeErr(err, "")
}

// submitted returns the changeset of s when it is submitted after all: another
// attempt of the run did, or a connection broke after the last step was done.
func (w *Writer) submitted(ctx context.Context, s *Session) (proposals.Changeset, bool) {
	cs, err := w.own(ctx, s.proposer, s.id)
	return cs, err == nil && cs.Status == proposals.StatusSubmitted
}

// Submit hands an open changeset of the caller to the reviewers. After that it
// takes no more changes.
func (w *Writer) Submit(ctx context.Context, source, id string) (Summary, error) {
	p, cs, err := w.take(ctx, source, id, attemptSubmit)
	if err != nil {
		return Summary{}, err
	}
	if cs.Status == proposals.StatusOpen && len(cs.Ops) == 0 {
		return Summary{}, &RefusedError{Reason: "this proposal has no changes to submit"}
	}
	now := w.deps.Clock.Now()
	out, err := w.deps.Store.Transition(ctx, id, p, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, now.Add(SubmittedLifetime), now)
	if err != nil {
		return Summary{}, explain(ctx, err, "")
	}
	return summarize(out), nil
}

// Withdraw takes back a changeset of the caller that is not decided yet. One
// that was never submitted is removed. A submitted one stays for a while as
// withdrawn, and counts against the caller's room until then.
func (w *Writer) Withdraw(ctx context.Context, source, id string) error {
	p, cs, err := w.take(ctx, source, id, attemptWithdraw)
	if err != nil {
		return err
	}
	now := w.deps.Clock.Now()
	if cs.Status == proposals.StatusOpen {
		err = w.deps.Store.Discard(ctx, id, p, cs.Source, now)
		if !errors.Is(err, proposals.ErrConflict) {
			return explain(ctx, err, "")
		}
	}
	_, err = w.deps.Store.Transition(ctx, id, p, []proposals.Status{proposals.StatusSubmitted},
		proposals.StatusWithdrawn, now.Add(proposals.MaxUnreviewedLifetime), now)
	if errors.Is(err, proposals.ErrConflict) {
		return &RefusedError{
			Reason: "this proposal can no longer be withdrawn: a person is handling it or has decided on it", Err: err,
		}
	}
	return explain(ctx, err, "")
}

// List returns one page of the caller's changesets, newest first, and the
// cursor of the next page, empty after the last.
func (w *Writer) List(ctx context.Context, source, after string) ([]Summary, string, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return nil, "", err
	}
	const page = 50
	found, next, err := w.deps.Store.List(ctx, proposals.Filter{Proposer: p.Identity},
		proposals.Page{After: after, Limit: page}, w.deps.Clock.Now())
	if errors.Is(err, proposals.ErrInvalid) {
		return nil, "", &RefusedError{Reason: "this page does not exist; start again at the first page", Err: err}
	}
	if err != nil {
		return nil, "", failed(ctx, "the proposals could not be read; try again later", err)
	}
	out := make([]Summary, len(found))
	for i, cs := range found {
		out[i] = Summary{ID: cs.ID, Status: cs.Status, Created: cs.Created, Expires: cs.Expires}
		for _, n := range cs.Counts {
			out[i].Changes += n
		}
	}
	return out, next, nil
}

// Describe returns one changeset of the caller and its changes.
func (w *Writer) Describe(ctx context.Context, source, id string) (Summary, []Change, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return Summary{}, nil, err
	}
	cs, err := w.own(ctx, p, id)
	if err != nil {
		return Summary{}, nil, asRefusal(ctx, err)
	}
	out := make([]Change, len(cs.Ops))
	for i, op := range cs.Ops {
		out[i] = changeOf(op)
	}
	return summarize(cs), out, nil
}

// take is the common start of a call that moves a changeset on: it takes one
// token of the rate limit and loads the changeset.
func (w *Writer) take(
	ctx context.Context, source, id, attempted string,
) (proposals.Proposer, proposals.Changeset, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return proposals.Proposer{}, proposals.Changeset{}, err
	}
	if ok, report := w.deps.Limiter.allow(p, source, w.deps.Clock.Now()); !ok {
		limited := rateRefusal()
		if report {
			w.recordChangeset(ctx, id, attempted, limited)
		}
		return p, proposals.Changeset{}, limited
	}
	cs, err := w.own(ctx, p, id)
	return p, cs, asRefusal(ctx, err)
}

// own loads a changeset of p. The store's Get does not match the proposer, so
// this is where a foreign changeset becomes one that does not exist.
func (w *Writer) own(ctx context.Context, p proposals.Proposer, id string) (proposals.Changeset, error) {
	if proposals.CheckID(id) != nil {
		return proposals.Changeset{}, storeErr(proposals.ErrNotFound, "")
	}
	cs, err := w.deps.Store.Get(ctx, id, w.deps.Clock.Now())
	if err != nil {
		return proposals.Changeset{}, storeErr(err, "")
	}
	if cs.Proposer.Identity != p.Identity {
		return proposals.Changeset{}, storeErr(proposals.ErrNotFound, "")
	}
	return cs, nil
}

func summarize(cs proposals.Changeset) Summary {
	return Summary{ID: cs.ID, Status: cs.Status, Created: cs.Created, Expires: cs.Expires, Changes: len(cs.Ops)}
}

func changeOf(op proposals.Op) Change {
	out := Change{
		Op: op.Seq, Kind: string(op.Kind), Type: op.Type, Target: op.Target.String(), Body: op.Body != nil,
		State: op.State,
	}
	values := op.Values
	if r := op.Relation; r != nil {
		out.Type, out.Target, values = r.Type, relationTarget(r.From, r.Type, r.To), r.Values
	}
	for _, v := range values {
		out.Properties = append(out.Properties, v.Property)
	}
	return out
}
