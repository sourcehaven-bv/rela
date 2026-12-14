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
	// Expires is zero when the caller may not read an entity the changeset
	// names, see [Writer.Describe], and in a list of submitted ones.
	Expires time.Time
	// Changes is the number of ops.
	Changes int
}

// The calls about a whole changeset, as the audit log names them.
const (
	attemptOpen     = "open"
	attemptRun      = "run"
	attemptSubmit   = "submit"
	attemptWithdraw = "withdraw"
)

// OpenChangeset returns a stored session of the principal on ctx. With an empty
// id the session has a new changeset, which is stored with its first op.
// Otherwise id must be an open changeset of the same principal and source, and
// the call takes a token of the rate limit.
//
// source is the label of where the changes come from. The transport chooses
// it; a client must not, because a schedule has room of its own.
func (w *Writer) OpenChangeset(ctx context.Context, source, id string) (*Session, error) {
	if id != "" {
		return w.reopen(ctx, source, id)
	}
	p, err := proposerOn(ctx, source)
	if err != nil {
		return nil, err
	}
	if id, err = randomChangesetID(); err != nil {
		return nil, err
	}
	return newSession(newChangeset(id, p, source)), nil
}

func (w *Writer) reopen(ctx context.Context, source, id string) (*Session, error) {
	_, cs, err := w.take(ctx, source, id, attemptOpen)
	if err != nil {
		return nil, err
	}
	if cs.Status != proposals.StatusOpen {
		return nil, w.refused(ctx, id, attemptOpen, explain(ctx, proposals.ErrConflict, ""))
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
	cs, err := w.own(ctx, p, source, id)
	switch {
	case errors.Is(err, proposals.ErrNotFound):
	case err != nil:
		return nil, asRefusal(ctx, err)
	case cs.Status != proposals.StatusOpen:
		return nil, &AlreadyProposedError{Changeset: id}
	default:
		if err = w.deps.Store.Discard(ctx, id, p, source, w.deps.Clock.Now()); err != nil {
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

// Finish ends the buffered session of a script that succeeded. It stores the ops
// and submits them in one go, or fails and leaves nothing stored. It returns the
// submitted changeset, or the zero Summary when there is none. It does nothing
// after [Session.Drop] or an earlier Finish.
//
// The work goes on when ctx is canceled, within a time limit.
func (w *Writer) Finish(ctx context.Context, s *Session) (Summary, error) {
	if s == nil || !s.buffered {
		return Summary{}, errors.New("proposer: Finish: needs a buffered session")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ops := s.end()
	if len(ops) == 0 {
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
	return handedIn(cs, w.deps.Clock.Now()), nil
}

// Drop ends the buffered session of a script that failed, and forgets its
// changes. It does nothing after [Writer.Finish], or on a session that stores
// each change at once.
func (s *Session) Drop() {
	if !s.buffered {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.end()
}

// end closes the session and returns the changes it held, none after the first
// call. The caller holds mu.
func (s *Session) end() ([]proposals.Op, []plannedOp) {
	stored, ops := s.cs.Ops, s.ops
	s.finished, s.cs.Ops, s.ops = true, nil, nil
	return stored, ops
}

// finish stores and submits ops, or leaves nothing stored. It plans them again
// first, because a run can take long: another write may have changed a row, and
// a reviewer compares with what is there now. When a row changes while the ops
// are stored, it does so again, at most [maxAttempts] times.
func (w *Writer) finish(
	ctx context.Context, s *Session, stored []proposals.Op, ops []plannedOp,
) (proposals.Changeset, error) {
	workCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	var err error
	for range maxAttempts {
		var created bool
		if ops, stored, _, err = w.planAllAgain(workCtx, ops, stored); err == nil {
			var cs proposals.Changeset
			if cs, created, err = w.storeRun(workCtx, s, stored, ops); err == nil {
				return cs, nil
			}
		}
		after := w.lookUp
		if created {
			after = w.cleanUp
		}
		if have, ok := after(ctx, s); ok {
			return have, nil
		}
		if !errors.Is(err, errMoved) {
			break
		}
	}
	return proposals.Changeset{}, asRefusal(workCtx, err)
}

// storeRun stores and submits ops, whose stored form is stored. created reports
// that there is a changeset to clean up after an error. The error is
// [errMoved] when a row changed since the ops were planned.
func (w *Writer) storeRun(
	ctx context.Context, s *Session, stored []proposals.Op, ops []plannedOp,
) (cs proposals.Changeset, created bool, err error) {
	now := w.deps.Clock.Now()
	fresh := newChangeset(s.id, s.proposer, s.source)
	fresh.Expires = now.Add(runLifetime)
	if fresh, err = w.deps.Store.Create(ctx, fresh, now); err != nil {
		return proposals.Changeset{}, false, storeErr(err, reasonWaiting)
	}
	cs, err = w.submitOps(ctx, fresh, stored, ops, now)
	return cs, true, err
}

// cleanUp removes the changeset that a failed attempt of a run created. The work
// may have failed because its time was up, so each step here gets its own. It
// returns the changeset when it turns out to be submitted.
func (w *Writer) cleanUp(ctx context.Context, s *Session) (proposals.Changeset, bool) {
	discardCtx, cancel := cleanupCtx(ctx)
	defer cancel()
	err := w.deps.Store.Discard(discardCtx, s.id, s.proposer, s.source, w.deps.Clock.Now())
	if err == nil || errors.Is(err, proposals.ErrNotFound) {
		return proposals.Changeset{}, false
	}
	if have, ok := w.lookUp(ctx, s); ok {
		return have, true
	}
	_ = failed(discardCtx, "a run left a proposal that was not submitted; it expires by itself", err)
	return proposals.Changeset{}, false
}

// lookUp is submitted with a time limit of its own.
func (w *Writer) lookUp(ctx context.Context, s *Session) (proposals.Changeset, bool) {
	readCtx, cancel := cleanupCtx(ctx)
	defer cancel()
	return w.submitted(readCtx, s)
}

// submitOps adds stored, the stored form of ops, to the empty cs and submits
// it. In between it checks every op once more, see planAgain. It also looks
// whether someone else changed the changeset: a purge takes out an op that
// names the row, also when the op copied nothing from it.
func (w *Writer) submitOps(
	ctx context.Context, cs proposals.Changeset, stored []proposals.Op, ops []plannedOp, now time.Time,
) (proposals.Changeset, error) {
	bare := slices.Clone(stored)
	for i := range bare {
		bare[i].Seq, bare[i].State = 0, ""
	}
	full, err := w.deps.Store.Append(ctx, cs.ID, cs.Proposer, cs.Source, cs.Revision, bare, now)
	if err != nil {
		return proposals.Changeset{}, storeErr(err, reasonFull)
	}
	_, _, same, err := w.planAllAgain(ctx, ops, stored)
	if err != nil {
		return proposals.Changeset{}, err
	}
	have, err := w.own(ctx, cs.Proposer, cs.Source, cs.ID)
	switch {
	case errors.Is(err, proposals.ErrNotFound):
		return proposals.Changeset{}, errMoved
	case err != nil:
		return proposals.Changeset{}, err
	case !same || have.Revision != full.Revision:
		return proposals.Changeset{}, errMoved
	}
	out, err := w.deps.Store.Transition(ctx, cs.ID, cs.Proposer, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, now.Add(SubmittedLifetime), now)
	return out, storeErr(err, "")
}

// submitted returns the changeset of s when it is submitted after all: another
// attempt of the run did, or a connection broke after the last step was done.
func (w *Writer) submitted(ctx context.Context, s *Session) (proposals.Changeset, bool) {
	cs, err := w.own(ctx, s.proposer, s.source, s.id)
	return cs, err == nil && (cs.Status == proposals.StatusSubmitted || cs.Status == proposals.StatusStale)
}

// Submit hands an open changeset of the caller to the reviewers. After that it
// takes no more changes.
func (w *Writer) Submit(ctx context.Context, source, id string) (Summary, error) {
	p, cs, err := w.take(ctx, source, id, attemptSubmit)
	if err != nil {
		return Summary{}, err
	}
	if cs.Status == proposals.StatusOpen && len(cs.Ops) == 0 {
		return Summary{}, w.refused(ctx, id, attemptSubmit,
			&RefusedError{Reason: "this proposal has no changes to submit", class: "empty"})
	}
	now := w.deps.Clock.Now()
	out, err := w.deps.Store.Transition(ctx, id, p, []proposals.Status{proposals.StatusOpen},
		proposals.StatusSubmitted, now.Add(SubmittedLifetime), now)
	if err != nil {
		return Summary{}, w.refused(ctx, id, attemptSubmit, explain(ctx, err, ""))
	}
	return handedIn(out, now), nil
}

// Withdraw takes back a changeset of the caller that is not decided yet. One
// that was never submitted is removed. A submitted one stays for a while as
// withdrawn, and counts against the caller's room until then.
func (w *Writer) Withdraw(ctx context.Context, source, id string) error {
	p, cs, err := w.take(ctx, source, id, attemptWithdraw)
	if err != nil {
		return err
	}
	return w.refused(ctx, id, attemptWithdraw, w.withdraw(ctx, p, cs))
}

func (w *Writer) withdraw(ctx context.Context, p proposals.Proposer, cs proposals.Changeset) error {
	now := w.deps.Clock.Now()
	if cs.Status == proposals.StatusOpen {
		err := w.deps.Store.Discard(ctx, cs.ID, p, cs.Source, now)
		if !errors.Is(err, proposals.ErrConflict) {
			return explain(ctx, err, "")
		}
	}
	from := []proposals.Status{proposals.StatusSubmitted, proposals.StatusStale}
	_, err := w.deps.Store.Transition(ctx, cs.ID, p, from, proposals.StatusWithdrawn,
		now.Add(proposals.MaxUnreviewedLifetime), now)
	if errors.Is(err, proposals.ErrConflict) {
		return &RefusedError{
			Reason: "this proposal can no longer be withdrawn: a person is handling it or has decided on it", Err: err,
			class: classClosed,
		}
	}
	return explain(ctx, err, "")
}

// List returns one page of the caller's changesets from source, newest first,
// and the cursor of the next page, empty after the last. It does not look which
// entities the caller may read, so it shows every changeset as
// [Writer.Describe] does when one of them is hidden.
func (w *Writer) List(ctx context.Context, source, after string) ([]Summary, string, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return nil, "", err
	}
	const page = 50
	found, next, err := w.deps.Store.List(ctx, proposals.Filter{Proposer: p.Identity, Source: source},
		proposals.Page{After: after, Limit: page}, w.deps.Clock.Now())
	if errors.Is(err, proposals.ErrInvalid) {
		return nil, "", &RefusedError{Reason: "this page does not exist; start again at the first page", Err: err}
	}
	if err != nil {
		return nil, "", failed(ctx, "the proposals could not be read; try again later", err)
	}
	out := make([]Summary, len(found))
	for i, cs := range found {
		out[i] = veiled(Summary{ID: cs.ID, Status: cs.Status, Created: cs.Created, Expires: cs.Expires},
			cs.Counts[proposals.OpStale])
		for _, n := range cs.Counts {
			out[i].Changes += n
		}
	}
	return out, next, nil
}

// take is the common start of a call about an existing changeset: it takes one
// token of the rate limit and loads the changeset. It records a refusal.
func (w *Writer) take(
	ctx context.Context, source, id, attempted string,
) (proposals.Proposer, proposals.Changeset, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return proposals.Proposer{}, proposals.Changeset{}, w.refused(ctx, id, attempted, err)
	}
	if ok, report := w.deps.Limiter.allow(p, source, w.deps.Clock.Now()); !ok {
		limited := rateRefusal()
		if report {
			w.recordChangeset(ctx, id, attempted, limited)
		}
		return p, proposals.Changeset{}, limited
	}
	cs, err := w.own(ctx, p, source, id)
	return p, cs, w.refused(ctx, id, attempted, asRefusal(ctx, err))
}

// refused records the refusal err of a call about changeset id, not more often
// than the limit for records allows, and returns err.
//
// Nil: accepted for err, and records nothing.
func (w *Writer) refused(ctx context.Context, id, attempted string, err error) error {
	if err != nil && w.deps.Limiter.allowRecord(userKeyOn(ctx), w.deps.Clock.Now()) {
		w.recordChangeset(ctx, id, attempted, err)
	}
	return err
}

// own loads a changeset that p proposed through source. The store's Get matches
// neither, so this is where a foreign changeset becomes one that does not exist.
func (w *Writer) own(
	ctx context.Context, p proposals.Proposer, source, id string,
) (proposals.Changeset, error) {
	if proposals.CheckID(id) != nil {
		return proposals.Changeset{}, storeErr(proposals.ErrNotFound, "")
	}
	cs, err := w.deps.Store.Get(ctx, id, w.deps.Clock.Now())
	if err != nil {
		return proposals.Changeset{}, storeErr(err, "")
	}
	if cs.Proposer.Identity != p.Identity || cs.Source != source {
		return proposals.Changeset{}, storeErr(proposals.ErrNotFound, "")
	}
	return cs, nil
}

// handedIn is the answer to a caller that submitted cs at now. A changeset
// whose entities are all gone is stale at once; the answer does not say so.
func handedIn(cs proposals.Changeset, now time.Time) Summary {
	out := summarize(cs)
	out.Status, out.Expires = proposals.StatusSubmitted, now.Add(SubmittedLifetime)
	return out
}

func summarize(cs proposals.Changeset) Summary {
	return Summary{ID: cs.ID, Status: cs.Status, Created: cs.Created, Expires: cs.Expires, Changes: len(cs.Ops)}
}
