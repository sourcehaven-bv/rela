package entitymanager

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/acl"
	"github.com/Sourcehaven-BV/rela/internal/audit"
	"github.com/Sourcehaven-BV/rela/internal/canonical"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// CheckState is what an op, a property or a hunk would do if the selection
// were applied now.
type CheckState string

// The states of a [Changesets.Check]. CheckAlready is a change whose effect is
// there already, or that a reviewer chose to leave out.
const (
	CheckApplies  CheckState = "applies"
	CheckAlready  CheckState = "already"
	CheckConflict CheckState = "conflict"
)

// OpCheck is what one selected op would do now. Outcome is derived from the
// states of Rows, which are masked: an op that changes only properties the
// reviewer cannot read is a conflict, never already.
type OpCheck struct {
	Seq     int
	Outcome CheckState
	// Rows holds the stored row of a patch. It is empty for other ops.
	Rows []RowCheck
}

// RowCheck is the judgement of one stored row. Version is the caller-view
// validator of the row as Check judged it: the digest the data-entry API
// serves as the ETag without edges, which leaves the reviewer's hidden
// properties out. It is empty when the row was not read.
type RowCheck struct {
	Ref        entity.Ref
	Version    string
	Properties []PropertyCheck
	// Body is set when the op changes the body.
	Body *BodyCheck
}

// PropertyCheck is the state of one property an op names.
type PropertyCheck struct {
	Property string
	State    CheckState
}

// BodyCheck is the state of the body. Hunks holds the state of each hunk, in
// the order of [bodyhunk.Diff] of the op's base and proposed body; it is nil
// when the body is judged as one unit.
type BodyCheck struct {
	State CheckState
	Hunks []CheckState
}

// ResolveChoice is what a reviewer chose for a conflict.
type ResolveChoice string

// The choices of a [Resolution].
const (
	// KeepLive leaves the property or hunk out.
	KeepLive ResolveChoice = "keep-live"
	// TakeProposed applies the property, or the whole body, although the
	// stored value moved.
	TakeProposed ResolveChoice = "take-proposed"
)

// Resolution is a reviewer's choice about one conflict of an op. It counts
// only while the row is at Version, the raw [store.VersionOf] that
// [Changesets.CheckResolution] returned. Version covers hidden values, so it
// must never leave the server.
type Resolution struct {
	// Property names the property; empty is the body.
	Property string
	// Hunk is the 1-based hunk of the body, and 0 the whole body.
	Hunk    int
	Choice  ResolveChoice
	Version string `json:"-"`
	// By is the reviewer who resolved it.
	By string
}

// ResolutionError refuses a resolution. Stale reports that the row changed
// since the reviewer checked it. The message names no stored value.
type ResolutionError struct {
	Reason string
	Stale  bool
}

func (e *ResolutionError) Error() string { return "cannot resolve this conflict: " + e.Reason }

// Unwrap returns [store.ErrConflict] for a stale validator.
func (e *ResolutionError) Unwrap() error {
	if e.Stale {
		return store.ErrConflict
	}
	return nil
}

const reasonUnreadable = "cannot be judged by a reviewer who cannot read it"

// Check judges the selection sel as [Changesets.Apply] would now, and writes
// nothing. Ops outside the selection are not judged. It is a report: like an
// affordance probe it records no denied write, and a refused op is a conflict
// rather than an error. Properties and a body the reviewer on ctx cannot read
// are conflicts whatever their values, so editing an op and checking it
// again cannot test guesses. An error is about the selection as a whole.
func (c *Changesets) Check(ctx context.Context, sel []ApplyOp) ([]OpCheck, error) {
	ctx = withAffordanceProbe(ctx)
	m := checkingHandle(FieldGated(c.m))
	if err := refuseProposedApply(ctx, m, sel); err != nil {
		return nil, err
	}
	if err := checkSelection(sel); err != nil {
		return nil, err
	}
	a := newApplyRun(m, ApplyRequest{Ops: sel})
	a.report = checkReport{}
	a.fold()
	if err := a.judge(ctx); err != nil {
		return nil, err
	}
	return checksOf(a), nil
}

// checkingHandle returns a copy of m for [Changesets.Check]: it records
// nothing and cannot write to the store.
func checkingHandle(m *Manager) *Manager {
	deps := m.deps
	deps.Store = newPlanStore(m.deps.Store)
	deps.Audit = audit.Nop{}
	return &Manager{deps: deps, fieldGate: m.fieldGate}
}

// judgedRow is what Check learned about one stored row.
type judgedRow struct {
	version string
	states  *rowStates
}

func (j *judgedRow) property(name string) CheckState {
	if j.states == nil {
		return CheckConflict
	}
	return j.states.props[name]
}

func (j *judgedRow) body() *BodyCheck {
	if j.states == nil || j.states.body == nil {
		return &BodyCheck{State: CheckConflict}
	}
	return j.states.body
}

// checkReport holds the judged rows of a Check run, by ref. Nil: the run
// applies.
type checkReport map[entity.Ref]*judgedRow

// note records the row u was judged on. It does nothing on a nil report.
func (r checkReport) note(u *applyUpdate, stored *entity.Entity, hidden map[string]struct{}, st *rowStates) {
	if r == nil {
		return
	}
	j := &judgedRow{states: st}
	if stored != nil {
		j.version = canonical.EntityETag(stored, hidden, nil)
	}
	r[u.ref] = j
}

// checksOf returns the report of the Check run a.
func checksOf(a *applyRun) []OpCheck {
	var out []OpCheck
	for _, op := range a.req.Ops {
		if op.State != ChangeSelected {
			continue
		}
		oc := OpCheck{Seq: op.Seq}
		if j, ok := a.report[op.Ref]; ok && op.Kind == ChangePatch {
			rc := RowCheck{Ref: op.Ref, Version: j.version}
			for _, name := range op.touched() {
				rc.Properties = append(rc.Properties, PropertyCheck{Property: name, State: j.property(name)})
			}
			if op.Content != nil {
				rc.Body = j.body()
			}
			oc.Rows = []RowCheck{rc}
		}
		oc.Outcome = outcomeOf(a, op, oc.Rows)
		out = append(out, oc)
	}
	return out
}

func outcomeOf(a *applyRun, op ApplyOp, rows []RowCheck) CheckState {
	if _, refused := a.refused[op.Seq]; refused {
		return CheckConflict
	}
	var states []CheckState
	for _, rc := range rows {
		for _, p := range rc.Properties {
			states = append(states, p.State)
		}
		if rc.Body != nil {
			states = append(states, rc.Body.State)
		}
	}
	switch {
	case slices.Contains(states, CheckConflict):
		return CheckConflict
	case slices.Contains(states, CheckApplies):
		return CheckApplies
	case len(states) > 0:
		return CheckAlready
	}
	if o, ok := a.outcome[op.Seq]; ok && o.Outcome == OutcomeAlready {
		return CheckAlready
	}
	return CheckApplies
}

// CheckResolution judges whether the reviewer on ctx may resolve a conflict
// on property of the stored row ref, and returns the raw version a
// [Resolution] holds. An empty property is the body. It refuses proposal
// mode, a row the reviewer cannot read or update, a property the reviewer
// cannot read, and a validator other than the [RowCheck.Version] of the row
// as the reviewer sees it now. The version covers hidden values: it must
// never leave the server.
func (c *Changesets) CheckResolution(ctx context.Context, ref entity.Ref, property, validator string) (string, error) {
	m := FieldGated(c.m)
	if err := refuseLiveWrite(ctx, m, entityUpdateRequest("", ref)); err != nil {
		return "", err
	}
	stored, err := m.deps.Store.GetEntity(ctx, ref)
	if errors.Is(err, store.ErrNotFound) {
		return "", newEntityNotFound(ref.String())
	}
	if err != nil {
		return "", err
	}
	if err := requireReadableRow(ctx, faceGateOf(m), ref.String(), []*entity.Entity{stored}); err != nil {
		if errors.Is(err, ErrEntityNotFound) {
			return "", newEntityNotFound(ref.String())
		}
		return "", err
	}
	if err := m.authorizeAndAudit(ctx, entityUpdateRequest(stored.Type, stored.Ref())); err != nil {
		return "", err
	}
	hidden := hiddenFields(ctx, m, stored)
	name := property
	if name == "" {
		name = bodyKey
	}
	if _, masked := hidden[name]; masked {
		return "", &ResolutionError{Reason: name + " " + reasonUnreadable}
	}
	if canonical.EntityETag(stored, hidden, nil) != validator {
		return "", &ResolutionError{Reason: "the entity changed since it was checked; check it again", Stale: true}
	}
	return string(store.VersionOf(stored)), nil
}

// fieldReadGate is the part of a [FieldWriteGate] that names the fields of a
// row the principal on ctx cannot read: properties, and [acl.ContentField]
// for the body.
type fieldReadGate interface {
	HiddenFields(ctx context.Context, e *entity.Entity) map[string]struct{}
}

// hiddenFields returns the fields of e that the principal on ctx cannot read.
// A field gate that cannot tell hides every field, so the comparisons of a
// changeset fail closed.
func hiddenFields(ctx context.Context, m *Manager, e *entity.Entity) map[string]struct{} {
	if !fieldGated(m) {
		return nil
	}
	if gate, ok := m.deps.FieldGate.(fieldReadGate); ok {
		return gate.HiddenFields(ctx, e)
	}
	out := map[string]struct{}{acl.ContentField: {}}
	for name := range e.Properties {
		out[name] = struct{}{}
	}
	if def, ok := m.deps.Meta.Entities[e.Type]; ok {
		for name := range maps.Keys(def.Properties) {
			out[name] = struct{}{}
		}
	}
	return out
}

// HiddenFields implements the read part of [FieldWriteGate]: nothing is
// hidden.
func (AllowAllFieldGate) HiddenFields(context.Context, *entity.Entity) map[string]struct{} {
	return nil
}
