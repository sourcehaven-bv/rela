package proposer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/entitymanager"
	"github.com/Sourcehaven-BV/rela/internal/principal"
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
// receipt. It records every refusal in the audit log once; those of the rate
// limit and those without a session not all, so that nobody can flood the log.
func (w *Writer) propose(ctx context.Context, ask request) (proposed, error) {
	call, p, err := callOn(ctx)
	if err != nil {
		if w.deps.Limiter.allowRecord(userKeyOn(ctx), w.deps.Clock.Now()) {
			w.recordOp(ctx, ask.op, &RefusedError{Reason: err.Error(), Err: err, class: "no-session"})
		}
		return proposed{}, err
	}
	if ok, report := w.deps.Limiter.allow(p, call.session.source, w.deps.Clock.Now()); !ok {
		limited := rateRefusal()
		if report {
			w.recordOp(ctx, ask.op, limited)
		}
		return proposed{}, limited
	}
	done, err := w.proposeIn(ctx, call.session, ask)
	if err != nil {
		w.recordOp(ctx, ask.op, err)
		return proposed{}, err
	}
	call.add(receiptOf(call.session.id, done))
	return done, nil
}

func rateRefusal() error {
	return &RefusedError{Reason: errRate.Error(), Err: errRate, class: "rate-limit"}
}

// userKeyOn returns the key of the user on ctx, and "" when there is none.
func userKeyOn(ctx context.Context) string {
	p, ok := principal.Stamped(ctx)
	if !ok {
		return ""
	}
	key, err := UserKeyOf(p)
	if err != nil {
		return ""
	}
	return key
}

// proposeIn checks ask and adds it to s.
func (w *Writer) proposeIn(ctx context.Context, s *Session, ask request) (proposed, error) {
	if err := checkRequest(ctx, ask); err != nil {
		return proposed{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return w.record(ctx, s, ask)
}

// record plans ask and adds it to s, again when another write came in between.
func (w *Writer) record(ctx context.Context, s *Session, ask request) (proposed, error) {
	if s.finished {
		return proposed{}, &RefusedError{Reason: reasonClosed, class: classClosed}
	}
	if len(s.cs.Ops) >= proposals.MaxOps {
		return proposed{}, &RefusedError{Reason: reasonFull, Err: proposals.ErrLimit, class: classLimit}
	}
	isNew := !s.stored
	var err error
	for range maxAttempts {
		var planned entitymanager.PlannedOp
		var op proposals.Op
		if planned, op, err = w.plan(ctx, s, ask); err != nil {
			break
		}
		if err = w.add(ctx, s, op); err == nil {
			planned.Op.Seq = proposals.LastSeq(s.cs.Ops)
			s.ops = append(s.ops, newPlannedOp(planned.Op, ask.op))
			err = w.confirm(ctx, s)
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
			err = proposals.ErrChanged
		}
	}
	if isNew {
		w.dropEmpty(ctx, s)
	}
	return proposed{}, asRefusal(ctx, err)
}

// newPlannedOp keeps with op how the caller asked for it.
func newPlannedOp(op, asked entitymanager.ChangeOp) plannedOp {
	asked.Ref, asked.Type = op.Ref, op.Type
	return plannedOp{ChangeOp: op, derived: slices.Collect(maps.Keys(asked.Rows)), asked: asked}
}

// tryAgain reports whether the op was not recorded because another write came
// first. A [RefusedError] is final, also when that was its cause.
func tryAgain(err error) bool {
	var final *RefusedError
	if errors.As(err, &final) {
		return false
	}
	return errors.Is(err, proposals.ErrChanged) || errors.Is(err, proposals.ErrIDTaken) || errors.Is(err, errMoved)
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
				"take at most %d KiB each, a body at most %d KiB, and text is valid UTF-8 without a NUL character",
				proposals.MaxValueBytes>>10, proposals.MaxTextBytes>>10),
			Err: err, class: classTooLarge,
		}
	}
	return planned, op, nil
}

// add puts op at the end of s: in memory for a buffered session, and otherwise
// in the store, which gets the changeset with its first op.
func (w *Writer) add(ctx context.Context, s *Session, op proposals.Op) error {
	now := w.deps.Clock.Now()
	if s.buffered {
		err := proposals.ApplyAppend(&s.cs, s.proposer, s.source, s.cs.Revision, []proposals.Op{op}, now)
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
	cs, err := w.deps.Store.Append(ctx, s.id, s.proposer, s.source, s.cs.Revision, []proposals.Op{op}, now)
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

// confirm checks the last op of s again now that it is stored, see
// recheck. When something changed it takes the op out again, and the
// error is one to try again on. An op that cannot be taken out, because a later
// one came in, stays: the apply refuses it and all that builds on it.
func (w *Writer) confirm(ctx context.Context, s *Session) error {
	if s.buffered {
		return nil
	}
	last := len(s.ops) - 1
	cause := w.recheck(ctx, s.ops[:last], s.ops[last], s.cs.Ops[len(s.cs.Ops)-1])
	if cause == nil {
		return nil
	}
	seq := s.ops[last].Seq
	undoCtx, cancel := cleanupCtx(ctx)
	defer cancel()
	if err := w.undo(undoCtx, s, seq); err != nil {
		return failed(undoCtx, fmt.Sprintf("change %d of proposal %s was stored but cannot be accepted, because what it "+
			"builds on changed meanwhile; withdraw this proposal and start a new one", seq, s.id), err)
	}
	var final *RefusedError
	if errors.As(cause, &final) || errors.Is(cause, proposals.ErrIDTaken) {
		return cause
	}
	return errMoved
}

// recheck checks that a stored op still is what the planner returns, which
// closes the time between the plan and the append. After the append a purge
// finds the op, and a live create cannot take a generated id any more.
//
// It returns [proposals.ErrIDTaken] for a generated id that was taken,
// [errMoved] when the row holds something else than the op copied from it, and
// the error of the planner when the op is not possible any more.
func (w *Writer) recheck(ctx context.Context, earlier []plannedOp, op plannedOp, stored proposals.Op) error {
	if op.Kind == entitymanager.ChangeCreate {
		return w.recheckID(ctx, op.ChangeOp)
	}
	ownRow := func(e plannedOp) bool { return e.Kind == entitymanager.ChangeCreate && e.Ref == op.Ref }
	if op.Kind == entitymanager.ChangePatch && slices.ContainsFunc(earlier, ownRow) {
		return nil
	}
	again, err := w.deps.Planner.Plan(ctx, changeOps(earlier), op.asked)
	if err != nil {
		return err
	}
	fresh, err := encodeOp(again)
	if err != nil {
		return err
	}
	if !sameBase(fresh, stored) {
		return errMoved
	}
	return nil
}

func (w *Writer) recheckID(ctx context.Context, op entitymanager.ChangeOp) error {
	if !op.Generated {
		return nil
	}
	taken, err := w.deps.IDs.IDTakenFolded(ctx, op.Ref.ID, "")
	if err != nil {
		return failed(ctx, "the server could not check the new id; nothing was proposed, so try again", err)
	}
	if taken {
		return proposals.ErrIDTaken
	}
	return nil
}

// sameBase reports whether a and b, two plans of one op, copied the same
// stored content.
func sameBase(a, b proposals.Op) bool {
	if a.BaseVersion != b.BaseVersion || (a.Body == nil) != (b.Body == nil) || len(a.Values) != len(b.Values) {
		return false
	}
	if a.Body != nil && a.Body.Base != b.Body.Base {
		return false
	}
	return slices.EqualFunc(a.Values, b.Values, func(x, y proposals.Value) bool {
		return x.Property == y.Property && bytes.Equal(x.Base, y.Base)
	})
}

// undo takes op seq out of the stored changeset, also when someone else changed
// another op meanwhile. An op that is gone already, because a purge removed it,
// is fine.
func (w *Writer) undo(ctx context.Context, s *Session, seq int) error {
	for range maxAttempts {
		cs, err := w.deps.Store.RemoveLast(ctx, s.id, s.proposer, s.source, s.cs.Revision, seq, w.deps.Clock.Now())
		if err == nil {
			return s.adopt(cs)
		}
		if !errors.Is(err, proposals.ErrChanged) {
			return err
		}
		if cs, err = w.own(ctx, s.proposer, s.id); err != nil {
			return err
		}
		if adoptErr := s.adopt(cs); adoptErr != nil {
			return adoptErr
		}
		if !slices.ContainsFunc(cs.Ops, func(op proposals.Op) bool { return op.Seq == seq }) {
			return nil
		}
	}
	return proposals.ErrChanged
}

// cleanupCtx returns a ctx for store work that must go on when ctx is done.
func cleanupCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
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
	undoCtx, cancel := cleanupCtx(ctx)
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

// checkSize refuses an op that is larger than the store takes, or that has text
// the store does not take, so that nothing is planned for it.
func checkSize(op entitymanager.ChangeOp, ids []string) error {
	refuse := func(format string, args ...any) error {
		return &RefusedError{Reason: fmt.Sprintf(format, args...), class: classTooLarge}
	}
	if slices.ContainsFunc(ids, func(id string) bool { return len(id) > maxIDBytes || !utf8.ValidString(id) }) {
		return refuse("the id is too long or is not valid UTF-8 text")
	}
	labels := []string{op.Type, op.Relation.Type, string(op.Ref.Face), string(op.Relation.FromFace)}
	if slices.ContainsFunc(labels, notALabel) {
		return refuse("the type or the face is too long or is not valid UTF-8 text")
	}
	if len(op.Values)+len(op.Unset)+len(op.Rows) > proposals.MaxValues {
		return refuse("one proposed change names at most %d properties", proposals.MaxValues)
	}
	names := slices.Concat(slices.Collect(maps.Keys(op.Values)), slices.Collect(maps.Keys(op.Rows)), op.Unset)
	if slices.ContainsFunc(names, notALabel) {
		return refuse("the name of a property is too long or is not valid UTF-8 text")
	}
	if op.Content != nil && (len(*op.Content) > proposals.MaxTextBytes || !utf8.ValidString(*op.Content)) {
		return refuse("the body cannot be proposed; it takes at most %d KiB of valid UTF-8 text",
			proposals.MaxTextBytes>>10)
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
			return refuse("the value of %s cannot be proposed; a value is plain data of at most %d KiB, with text in "+
				"valid UTF-8", cleanText(name, proposals.MaxLabelRunes), proposals.MaxValueBytes>>10)
		}
	}
	return nil
}

func notALabel(s string) bool {
	return !utf8.ValidString(s) || utf8.RuneCountInString(s) > proposals.MaxLabelRunes
}
