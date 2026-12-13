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

// OpenChangeset returns a stored session of the principal on ctx. source is
// the label of where the changes come from. With an empty id the session has a
// new changeset, which is stored with its first op. Otherwise id must be an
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
	usage, err := w.deps.Store.Usage(ctx, p.Identity, source, w.deps.Clock.Now())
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
	ops := s.cs.Ops
	s.cs.Ops, s.ops = nil, nil
	if !succeeded || len(ops) == 0 {
		return Summary{}, nil
	}
	if _, err := s.ownerOn(ctx); err != nil {
		return Summary{}, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	now := w.deps.Clock.Now()
	fresh := newChangeset(s.id, s.proposer, s.source)
	fresh.Expires = now.Add(runLifetime)
	if _, err := w.deps.Store.Create(ctx, fresh, now); err != nil {
		if have, ok := w.submitted(ctx, s); ok {
			return summarize(have), nil
		}
		return Summary{}, explain(ctx, err, reasonWaiting)
	}
	cs, err := w.submitOps(ctx, fresh, ops, now)
	if err == nil {
		return summarize(cs), nil
	}
	if discardErr := w.deps.Store.Discard(ctx, s.id, s.proposer, s.source, now); discardErr != nil {
		if have, ok := w.submitted(ctx, s); ok {
			return summarize(have), nil
		}
		_ = failed(ctx, "a run left a proposal that was not submitted; it expires by itself", discardErr)
	}
	return Summary{}, asRefusal(ctx, err)
}

// submitOps adds ops to the stored, empty cs and submits it.
func (w *Writer) submitOps(
	ctx context.Context, cs proposals.Changeset, ops []proposals.Op, now time.Time,
) (proposals.Changeset, error) {
	bare := slices.Clone(ops)
	for i := range bare {
		bare[i].Seq, bare[i].State = 0, ""
	}
	stored, err := w.deps.Store.Append(ctx, cs.ID, cs.Proposer, cs.Source, 0, bare, now)
	if err != nil {
		return proposals.Changeset{}, storeErr(err, reasonFull)
	}
	for _, op := range stored.Ops {
		if !op.Generated {
			continue
		}
		taken, idErr := w.deps.IDs.IDTakenFolded(ctx, op.Target.ID, "")
		if idErr != nil {
			return proposals.Changeset{}, storeErr(idErr, "")
		}
		if taken {
			return proposals.Changeset{}, storeErr(proposals.ErrIDTaken, "")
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
	p, cs, err := w.take(ctx, source, id)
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
	p, cs, err := w.take(ctx, source, id)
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
func (w *Writer) take(ctx context.Context, source, id string) (proposals.Proposer, proposals.Changeset, error) {
	p, err := proposerOn(ctx, source)
	if err != nil {
		return proposals.Proposer{}, proposals.Changeset{}, err
	}
	if ok, _ := w.deps.Limiter.allow(p.Identity, w.deps.Clock.Now()); !ok {
		return p, proposals.Changeset{}, &RefusedError{Reason: errRate.Error(), Err: errRate}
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
