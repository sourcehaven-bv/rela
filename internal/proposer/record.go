package proposer

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/proposals"
)

// request is one write as the caller asked for it.
type request struct {
	op entitymanager.ChangeOp
	// unsupported says why a proposal cannot carry the write; empty when it can.
	unsupported string
	// noCascade refuses a delete that takes relations along.
	noCascade bool
}

// proposed is one recorded op.
type proposed struct {
	op       entitymanager.ChangeOp
	warnings []entity.Warning
}

// propose checks one write, records it in the changeset on ctx and adds its
// receipt. It records every refusal in the audit log, those of the rate limit
// once per [reportEvery].
func (w *Writer) propose(ctx context.Context, ask request) (proposed, error) {
	call, p, err := callOn(ctx)
	if err != nil {
		w.recordRefusal(ctx, ask.op, &RefusedError{Reason: err.Error(), Err: err, class: "no-session"})
		return proposed{}, err
	}
	if ok, report := w.deps.Limiter.allow(p.Identity, w.deps.Clock.Now()); !ok {
		limited := &RefusedError{Reason: errRate.Error(), Err: errRate, class: "rate-limit"}
		if report {
			w.recordRefusal(ctx, ask.op, limited)
		}
		return proposed{}, limited
	}
	if err = checkRequest(ctx, ask); err != nil {
		w.recordRefusal(ctx, ask.op, err)
		return proposed{}, err
	}
	s := call.session
	s.mu.Lock()
	defer s.mu.Unlock()
	done, err := w.record(ctx, s, ask)
	if err != nil {
		return proposed{}, err
	}
	call.add(receiptOf(s.id, done))
	return done, nil
}

// record plans ask and adds it to s, again when another write came in between.
func (w *Writer) record(ctx context.Context, s *Session, ask request) (proposed, error) {
	if s.finished {
		return proposed{}, &RefusedError{Reason: reasonClosed}
	}
	if len(s.cs.Ops) >= proposals.MaxOps {
		return proposed{}, &RefusedError{Reason: reasonFull, Err: proposals.ErrLimit}
	}
	isNew := !s.stored
	var err error
	for range maxAttempts {
		var planned entitymanager.PlannedOp
		var op proposals.Op
		if planned, op, err = w.plan(ctx, s, ask); err != nil {
			w.recordRefusal(ctx, ask.op, err)
			break
		}
		if err = w.add(ctx, s, op); err == nil {
			planned.Op.Seq = proposals.LastSeq(s.cs.Ops)
			s.ops = append(s.ops, plannedOp{ChangeOp: planned.Op, derived: slices.Collect(maps.Keys(ask.op.Rows))})
			err = w.confirmID(ctx, s, planned.Op)
		}
		if err == nil {
			return proposed{op: planned.Op, warnings: planned.Warnings}, nil
		}
		if !tryAgain(err) {
			break
		}
		if errors.Is(err, proposals.ErrChanged) {
			if err = w.reload(ctx, s); err != nil {
				break
			}
		}
	}
	if err == nil {
		err = proposals.ErrChanged
	}
	if isNew {
		w.dropEmpty(ctx, s)
	}
	return proposed{}, asRefusal(ctx, err)
}

// tryAgain reports whether the op was not recorded because another write came
// first. A [RefusedError] is final, also when that was its cause.
func tryAgain(err error) bool {
	var final *RefusedError
	return !errors.As(err, &final) && (errors.Is(err, proposals.ErrChanged) || errors.Is(err, proposals.ErrIDTaken))
}

// asRefusal explains the errors of the proposal store. Those of the planner
// and earlier refusals stay as they are, so a caller can tell them apart.
func asRefusal(ctx context.Context, err error) error {
	var stored *storeError
	switch {
	case errors.As(err, &stored):
		return explain(ctx, stored.err, stored.full)
	case tryAgain(err):
		return explain(ctx, err, "")
	}
	return err
}

// storeError is an error of the proposal store. full is the reason to give
// when it reports a cap.
type storeError struct {
	err  error
	full string
}

func (e *storeError) Error() string { return e.err.Error() }

func (e *storeError) Unwrap() error { return e.err }

// plan checks ask against the ops of s and returns it in both forms.
func (w *Writer) plan(
	ctx context.Context, s *Session, ask request,
) (entitymanager.PlannedOp, proposals.Op, error) {
	planned, err := w.deps.Planner.Plan(ctx, s.earlier(), ask.op)
	if err != nil {
		return entitymanager.PlannedOp{}, proposals.Op{}, err
	}
	if ask.noCascade && planned.TakesRelations {
		return entitymanager.PlannedOp{}, proposals.Op{}, entity.ErrHasRelations
	}
	op, err := encodeOp(planned)
	if err == nil {
		err = proposals.CheckOp(op)
	}
	if err != nil {
		return entitymanager.PlannedOp{}, proposals.Op{}, &RefusedError{
			Reason: fmt.Sprintf("this change does not fit in a proposal: the current and the new value of a property "+
				"take at most %d KiB each, a body at most %d KiB, and text has no NUL character",
				proposals.MaxValueBytes>>10, proposals.MaxTextBytes>>10),
			Err: err, class: "too-large",
		}
	}
	return planned, op, nil
}

// add puts op at the end of s: in memory for a buffered session, and otherwise
// in the store, which gets the changeset with its first op.
func (w *Writer) add(ctx context.Context, s *Session, op proposals.Op) error {
	now := w.deps.Clock.Now()
	after := proposals.LastSeq(s.cs.Ops)
	if s.buffered {
		err := proposals.ApplyAppend(&s.cs, s.proposer, s.source, after, []proposals.Op{op}, now)
		return storeErr(err, reasonFull)
	}
	if !s.stored {
		s.cs.Expires = now.Add(OpenLifetime)
		cs, err := w.deps.Store.Create(ctx, s.cs, now)
		if err != nil {
			return storeErr(err, reasonWaiting)
		}
		s.cs, s.stored = cs, true
	}
	cs, err := w.deps.Store.Append(ctx, s.id, s.proposer, s.source, after, []proposals.Op{op}, now)
	if err != nil {
		return storeErr(err, reasonFull)
	}
	s.cs = cs
	return nil
}

func storeErr(err error, full string) error {
	if err == nil {
		return nil
	}
	return &storeError{err: err, full: full}
}

// confirmID checks that the generated id of a stored create is still free. A
// live create can take it between the plan and the append; after the append it
// cannot. When it is taken the op is removed again, and the error is
// [proposals.ErrIDTaken]. An op that cannot be removed, because a later one
// came in, stays: the apply refuses it and all that builds on it.
func (w *Writer) confirmID(ctx context.Context, s *Session, op entitymanager.ChangeOp) error {
	if s.buffered || !op.Generated {
		return nil
	}
	taken, err := w.deps.IDs.IDTakenFolded(ctx, op.Ref.ID, "")
	if err == nil && !taken {
		return nil
	}
	undoCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	cs, undoErr := w.deps.Store.RemoveLast(undoCtx, s.id, s.proposer, s.source, op.Seq, w.deps.Clock.Now())
	if undoErr != nil {
		return failed(undoCtx, fmt.Sprintf("change %d of proposal %s was stored but cannot be accepted, because its id "+
			"was taken meanwhile; withdraw this proposal and start a new one", op.Seq, s.id), undoErr)
	}
	if adoptErr := s.adopt(cs); adoptErr != nil {
		return failed(ctx, reasonServer, adoptErr)
	}
	if err != nil {
		return failed(ctx, "the server could not check the new id; nothing was proposed, so try again", err)
	}
	return proposals.ErrIDTaken
}

// reload reads the changeset again after another write to it.
func (w *Writer) reload(ctx context.Context, s *Session) error {
	if s.buffered {
		return proposals.ErrConflict
	}
	cs, err := w.own(ctx, s.proposer, s.id)
	if err != nil {
		return err
	}
	if cs.Status != proposals.StatusOpen || cs.Source != s.source {
		return storeErr(proposals.ErrConflict, "")
	}
	if len(cs.Ops) >= proposals.MaxOps {
		return storeErr(proposals.ErrLimit, reasonFull)
	}
	if err := s.adopt(cs); err != nil {
		return failed(ctx, reasonServer, err)
	}
	return nil
}

// dropEmpty removes a changeset that this call created and that got no op.
func (w *Writer) dropEmpty(ctx context.Context, s *Session) {
	if !s.stored || len(s.cs.Ops) > 0 {
		return
	}
	undoCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	err := w.deps.Store.Discard(undoCtx, s.id, s.proposer, s.source, w.deps.Clock.Now())
	if err != nil {
		_ = failed(undoCtx, "an empty proposal was left behind", err)
		return
	}
	s.stored = false
}

func receiptOf(changeset string, done proposed) Receipt {
	op := done.op
	out := Receipt{
		Changeset: changeset, Op: op.Seq, Kind: string(op.Kind), Type: op.Type, Target: op.Ref.String(),
		Warnings: slices.Clone(done.warnings),
	}
	if op.Relation != (entity.RelationKey{}) {
		out.Type, out.Target = op.Relation.Type, relationTarget(
			entity.Ref{ID: op.Relation.From, Face: op.Relation.FromFace}, op.Relation.Type, op.Relation.To)
	}
	return out
}

func relationTarget(from entity.Ref, typ, to string) string {
	return from.String() + " " + typ + " " + to
}

// checkRequest refuses what a proposal cannot carry, before anything is read.
func checkRequest(ctx context.Context, ask request) error {
	unsupported := ask.unsupported
	ids := []string{ask.op.Ref.ID, ask.op.Relation.From, ask.op.Relation.To}
	switch {
	case unsupported != "":
	case entitymanager.WantsWriteToken(ctx):
		unsupported = expectationUnsupported
	case slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(id, "@") }):
		unsupported = "an id cannot contain @; name the face by itself"
	}
	if unsupported != "" {
		return &RefusedError{Reason: unsupported, class: "unsupported"}
	}
	return checkSize(ask.op, ids)
}

// maxIDBytes is the longest id that is worth looking up.
const maxIDBytes = 512

// checkSize refuses an op that is larger than the store takes, so that nothing
// is planned for it.
func checkSize(op entitymanager.ChangeOp, ids []string) error {
	tooLarge := func(format string, args ...any) error {
		return &RefusedError{Reason: fmt.Sprintf(format, args...), class: "too-large"}
	}
	if slices.ContainsFunc(ids, func(id string) bool { return len(id) > maxIDBytes }) {
		return tooLarge("the id is too long")
	}
	if len(op.Values)+len(op.Unset)+len(op.Rows) > proposals.MaxValues {
		return tooLarge("one proposed change names at most %d properties", proposals.MaxValues)
	}
	if op.Content != nil && len(*op.Content) > proposals.MaxTextBytes {
		return tooLarge("the body is too large to propose; it takes at most %d KiB", proposals.MaxTextBytes>>10)
	}
	values := maps.Clone(op.Values)
	if values == nil {
		values = map[string]any{}
	}
	for name, rows := range op.Rows {
		values[name] = rows
	}
	for name, v := range values {
		raw, err := encodeJSON(v)
		if err != nil || len(raw) > proposals.MaxValueBytes {
			return tooLarge("the value of %s cannot be proposed; a value is plain data of at most %d KiB",
				cleanText(name, proposals.MaxLabelRunes), proposals.MaxValueBytes>>10)
		}
	}
	return nil
}
