package entitymanager

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/bodyhunk"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// ChangeState is what a reviewer decided about an op, as far as
// [Changesets.Apply] needs it.
type ChangeState string

// The states of an [ApplyOp]. ChangeOther is an op that is open, rejected or
// withdrawn.
const (
	ChangeSelected ChangeState = "selected"
	ChangeAccepted ChangeState = "accepted"
	ChangeOther    ChangeState = "other"
)

// ApplyOp is one op of the changeset that [Changesets.Apply] is called for.
type ApplyOp struct {
	ChangeOp

	State ChangeState
	// Base, BaseContent and BaseVersion are those of the [PlannedOp].
	Base        map[string]any
	BaseContent *string
	BaseVersion string `json:"-"`
	// TakeAlong is the digest of the [DeletePreview] the reviewer saw.
	TakeAlong string
	// EditedBy is the reviewer who changed a proposed value, or empty.
	EditedBy string
	// Resolved are the reviewers' choices about conflicts of a patch. Those
	// of the first selected op of a chain count; see [Resolution].
	Resolved []Resolution
}

// ApplyRequest names the ops of one changeset that the principal on the
// context accepts.
type ApplyRequest struct {
	// Proposer is recorded with every write. Its EditedBy is ignored; that
	// of each op counts.
	Proposer audit.Proposal
	// Ops are all ops of the changeset in order, whatever their state.
	Ops []ApplyOp
	// Clears are the relations that the reviewer agreed to lose because the
	// selection puts them out of scope (`on_change: clear`). Apply refuses with
	// a [*ClearsError] when it would delete others that the reviewer can see.
	// It never says whether it deletes one that the reviewer cannot see: each
	// relation that can have such an effect gets the same warning.
	Clears []entity.RelationKey
	// Record stores the outcomes with the changeset. It runs last in the
	// transaction and writes through view only. Its error rolls the whole
	// apply back, where the store can.
	Record func(ctx context.Context, view store.Store, outcomes []ApplyOutcome) error
}

// The outcomes of an op. OutcomeAlready is an op whose effect was there
// before it was applied.
const (
	OutcomeApplied = "applied"
	OutcomeAlready = "already"
)

// FollowUpFailed is the code of an op that was stored while a step after the
// commit failed, such as an automation. The log has the details.
const FollowUpFailed = "follow_up_failed"

// ApplyOutcome is the result of one selected op.
type ApplyOutcome struct {
	Seq      int
	Outcome  string
	Warnings []entity.Warning
	// AutomationWarnings are those of the automations. Like FollowUp, they
	// are not complete yet when [ApplyRequest.Record] runs.
	AutomationWarnings []string
	// FollowUp is empty or [FollowUpFailed]. It is not known yet when
	// [ApplyRequest.Record] runs.
	FollowUp string
}

// ApplyResult holds one outcome per selected op, in the order of the ops.
type ApplyResult struct{ Outcomes []ApplyOutcome }

// OpError is the refusal of one op.
type OpError struct {
	Seq int
	Err error
}

// ApplyError reports why [Changesets.Apply] failed. Ops has the refused ops,
// as far as known: the first failure after the checks ends the apply. Joint is
// set for an error that belongs to the selection as a whole. Nothing was
// applied, except on a store that cannot roll back. There Written holds the
// ops that stayed as a whole; parts of another one may have stayed too.
type ApplyError struct {
	Ops     []OpError
	Joint   error
	Written []int
}

func (e *ApplyError) Error() string {
	parts := make([]string, 0, len(e.Ops)+1)
	for _, op := range e.Ops {
		parts = append(parts, fmt.Sprintf("change %d: %v", op.Seq, op.Err))
	}
	if e.Joint != nil {
		parts = append(parts, e.Joint.Error())
	}
	return "the selected changes were not applied: " + strings.Join(parts, "; ")
}

// Unwrap returns every error, so that errors.Is and errors.As find each.
func (e *ApplyError) Unwrap() []error {
	out := make([]error, 0, len(e.Ops)+1)
	for _, op := range e.Ops {
		out = append(out, op.Err)
	}
	if e.Joint != nil {
		out = append(out, e.Joint)
	}
	return out
}

// ChangeConflictError reports an op that no longer fits what is stored, or
// the other selected ops. Property names the value that differs, if one does.
// It never holds a stored value.
type ChangeConflictError struct{ Property, Reason string }

func (e *ChangeConflictError) Error() string {
	if e.Property != "" {
		return e.Property + " " + e.Reason
	}
	return e.Reason
}

// ClearsError reports the relations that the selected ops delete because they
// go out of scope. Relations has all that the reviewer can read; others may
// go too.
type ClearsError struct{ Relations []entity.RelationKey }

func (e *ClearsError) Error() string {
	return fmt.Sprintf("the selected changes also delete %d relations that go out of scope; %s",
		len(e.Relations), hiddenClears)
}

const (
	warningClearsHidden = "change_may_clear_hidden"
	hiddenClears        = "relations that you cannot see may be deleted too"
)

const (
	applyWriteLimit    = 30 * time.Second
	applyFollowUpLimit = 2 * time.Minute
	// maxTakeAlong bounds the rows and relations that the selected deletes
	// take along, because they are deleted in one transaction.
	maxTakeAlong = 1000
)

var (
	errApplyLimit = errors.New("entitymanager: applying the changes took too long and was stopped")
	errApplyPanic = errors.New("entitymanager: applying the changes stopped unexpectedly")
	// errApplyStale reports that something Apply judged changed before it
	// was written. Apply judges again once.
	errApplyStale = fmt.Errorf("the data changed while the changes were applied: %w", store.ErrConflict)
)

// Apply writes the selected ops as the principal on ctx, who reviewed them,
// in one transaction. Every check of an ordinary write runs again. A refused
// op refuses the selection; the [*ApplyError] then names the refused ops.
//
// Apply refuses a context in proposal mode, so a proposer cannot accept its
// own ops. The caller must hold the claim on the selected ops, and
// [ApplyRequest.Record] must fail when the claim is gone.
//
// See the entitymanager AGENTS.md, "Applying a changeset".
func (c *Changesets) Apply(ctx context.Context, req ApplyRequest) (*ApplyResult, error) {
	m := FieldGated(c.m)
	if err := refuseProposedApply(ctx, m, req.Ops); err != nil {
		return nil, err
	}
	if err := req.check(); err != nil {
		return nil, err
	}
	for attempt := 1; ; attempt++ {
		res, err := c.applyOnce(ctx, m, req)
		if errors.Is(err, errApplyStale) && attempt == 1 && !keptWrites(err) {
			continue
		}
		return res, err
	}
}

// keptWrites reports whether err left writes on a store without rollback.
func keptWrites(err error) bool {
	failed, ok := errors.AsType[*ApplyError](err)
	return ok && len(failed.Written) > 0
}

func (c *Changesets) applyOnce(ctx context.Context, m *Manager, req ApplyRequest) (*ApplyResult, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	a := newApplyRun(m, req)
	a.fold()
	if err := a.refusal(); err != nil {
		return nil, err
	}
	if err := a.judge(ctx); err != nil {
		return nil, a.fail(err)
	}
	if err := a.refusal(); err != nil {
		return nil, err
	}
	if err := a.prepareWrites(ctx); err != nil {
		return nil, a.fail(err)
	}
	if err := a.storeAll(ctx, cancel); err != nil {
		return nil, a.fail(err)
	}
	(&applyFollowUp{a}).run() //nolint:contextcheck // each unit runs on the ctx it was prepared with
	return &ApplyResult{Outcomes: a.outcomes()}, nil
}

// newApplyRun returns a run of req on a copy of m whose transition guard
// decides each permission once.
func newApplyRun(m *Manager, req ApplyRequest) *applyRun {
	deps := m.deps
	if deps.TransitionChecks.Guard != nil {
		deps.TransitionChecks.Guard = &judgedGuard{inner: deps.TransitionChecks.Guard, held: map[[2]string]bool{}}
	}
	return &applyRun{
		m: &Manager{deps: deps, fieldGate: m.fieldGate}, req: req,
		refused: map[int]error{}, outcome: map[int]*ApplyOutcome{}, resolved: map[entity.Ref]store.EntityVersion{},
		diffs: bodyhunk.NewBudget(MaxBodyEdits),
	}
}

// refuseProposedApply refuses and audits an apply in proposal mode, as any
// live write there.
func refuseProposedApply(ctx context.Context, m *Manager, ops []ApplyOp) error {
	req := acl.WriteRequest{Op: acl.OpUpdate, Subject: acl.NewEntitySubject("", "", "")}
	i := slices.IndexFunc(ops, func(op ApplyOp) bool { return op.State == ChangeSelected })
	if i >= 0 {
		op := ops[i]
		req.Subject = acl.NewEntitySubject(op.Type, op.Ref.ID, op.Ref.Face)
		if op.onEdge() {
			req = RelationCreateRequest(m.deps.Meta, op.Relation.Type, "", op.Relation.From, op.Relation.FromFace)
		}
	}
	return refuseLiveWrite(ctx, m, req)
}

// check refuses a request that is incomplete or too large, or that holds two
// ops on one relation. Its errors are bugs of the caller.
func (r ApplyRequest) check() error {
	switch {
	case r.Proposer.Changeset == "":
		return errors.New("entitymanager: Apply: a changeset id is required")
	case r.Proposer.User == "":
		return errors.New("entitymanager: Apply: a proposer is required")
	case r.Record == nil:
		return errors.New("entitymanager: Apply: Record is required")
	}
	return checkSelection(r.Ops)
}

// checkSelection refuses ops that hold a seq twice, two ops on one relation,
// an unplanned op, or no or too many selected ones.
func checkSelection(ops []ApplyOp) error {
	selected, seqs, edges := 0, map[int]bool{}, map[entity.RelationKey]bool{}
	for _, op := range ops {
		if seqs[op.Seq] {
			return fmt.Errorf("entitymanager: Apply: change %d is given twice", op.Seq)
		}
		seqs[op.Seq] = true
		if op.State != ChangeSelected {
			continue
		}
		selected++
		if err := op.checkApplicable(); err != nil {
			return err
		}
		if op.onEdge() && edges[op.Relation] {
			return fmt.Errorf("entitymanager: Apply: change %d is the second one on its relation", op.Seq)
		}
		edges[op.Relation] = op.onEdge()
	}
	if selected == 0 {
		return errors.New("entitymanager: Apply: no change is selected")
	}
	if selected > MaxBatchOperations {
		return fmt.Errorf("entitymanager: Apply: at most %d changes at once", MaxBatchOperations)
	}
	return nil
}

// checkApplicable refuses an op that Plan did not finish.
func (op ApplyOp) checkApplicable() error {
	if err := op.checkShape(); err != nil {
		return err
	}
	complete := op.Ref.ID != "" && op.Type != "" && len(op.Rows) == 0
	switch op.Kind {
	case ChangeRelate, ChangeUnrelate:
		complete = op.Relation.From != "" && op.Relation.Type != "" && op.Relation.To != ""
	case ChangeCreate, ChangePatch, ChangeDelete:
	default:
		complete = false
	}
	if !complete {
		return fmt.Errorf("entitymanager: Apply: change %d is not a planned change", op.Seq)
	}
	return nil
}

func (op ChangeOp) onEdge() bool { return op.Kind == ChangeRelate || op.Kind == ChangeUnrelate }

// MaxBodyEdits caps the edit distance that the body diffs of one Check or
// Apply attempt spend together. A body past it is judged as one unit.
const MaxBodyEdits = 4 * bodyhunk.MaxEdits

// applyRun is one attempt of [Changesets.Apply]. Its steps run in the order
// fold, judge, prepareWrites, storeAll, followUp.
type applyRun struct {
	m   *Manager
	req ApplyRequest

	refused map[int]error
	outcome map[int]*ApplyOutcome
	written []int

	creates   []*applyCreate
	updates   []*applyUpdate
	deletes   []*applyDelete
	relations applyRelations
	// final holds the rows as the transaction leaves them, for their versions.
	// That includes rows that only a relation trigger changed.
	final map[entity.Ref]*entity.Entity
	// report collects the judged rows of a [Changesets.Check]. Nil: the run
	// applies.
	report checkReport
	// resolved holds the version of each row that a reviewer's resolution
	// left with nothing to write, as it was judged.
	resolved map[entity.Ref]store.EntityVersion
	// diffs pays for every body diff of the run, see [MaxBodyEdits].
	diffs *bodyhunk.Budget
}

// applyUnit is the part every kind of write shares.
type applyUnit struct {
	seqs     []int
	editedBy string
	commits  *commitList
}

// refuse records the first error of op seq.
func (a *applyRun) refuse(seq int, err error) {
	if _, done := a.refused[seq]; !done {
		a.refused[seq] = err
	}
}

// refusal returns the refused ops as one error, or nil.
func (a *applyRun) refusal() error {
	if len(a.refused) == 0 {
		return nil
	}
	out := &ApplyError{}
	for _, op := range a.req.Ops {
		if err, ok := a.refused[op.Seq]; ok {
			out.Ops = append(out.Ops, OpError{Seq: op.Seq, Err: err})
		}
	}
	return out
}

// unitError is an error that belongs to the ops seqs.
type unitError struct {
	seqs []int
	err  error
}

func (e *unitError) Error() string { return e.err.Error() }
func (e *unitError) Unwrap() error { return e.err }

func (u applyUnit) wrap(err error) error {
	if err == nil {
		return nil
	}
	return &unitError{seqs: u.seqs, err: err}
}

// fail turns err into the [*ApplyError] for the caller.
func (a *applyRun) fail(err error) error {
	out := &ApplyError{Written: a.written}
	if of, ok := errors.AsType[*unitError](err); ok {
		for _, seq := range of.seqs {
			out.Ops = append(out.Ops, OpError{Seq: seq, Err: of.err})
		}
		return out
	}
	if rel, ok := errors.AsType[*RelationCreateError](err); ok {
		if seq, found := a.relations.seqOf[rel.Key]; found {
			out.Ops = []OpError{{Seq: seq, Err: rel.Err}}
			return out
		}
	}
	if rule, ok := errors.AsType[*relationRuleError](err); ok {
		for _, op := range a.req.Ops {
			if _, written := a.relations.seqOf[op.Relation]; written && op.State == ChangeSelected &&
				(slices.Contains(rule.ids, op.Relation.From) || slices.Contains(rule.ids, op.Relation.To)) {

				out.Ops = append(out.Ops, OpError{Seq: op.Seq, Err: rule.err})
			}
		}
		if len(out.Ops) > 0 {
			return out
		}
	}
	out.Joint = err
	return out
}

// done sets the outcome of the ops seqs.
func (a *applyRun) done(outcome string, warnings []entity.Warning, seqs ...int) {
	for _, seq := range seqs {
		a.outcome[seq] = &ApplyOutcome{Seq: seq, Outcome: outcome, Warnings: warnings}
	}
}

func (a *applyRun) outcomes() []ApplyOutcome {
	out := make([]ApplyOutcome, 0, len(a.outcome))
	for _, op := range a.req.Ops {
		if o, ok := a.outcome[op.Seq]; ok {
			out = append(out, *o)
		}
	}
	return out
}

// as returns ctx for the writes of a unit: attributed to the principal on
// ctx, the proposer, and the reviewer who edited the values.
func (a *applyRun) as(ctx context.Context, editedBy string) context.Context {
	return credit(ctx, a.req.Proposer, editedBy, "")
}

// credit returns ctx for a write that applies a change of proposal p, edited
// by editedBy, that follows the resolutions of resolvedBy.
func credit(ctx context.Context, p audit.Proposal, editedBy, resolvedBy string) context.Context {
	p.EditedBy, p.ResolvedBy = editedBy, resolvedBy
	return withStoreAttribution(audit.WithProposal(ctx, p))
}
