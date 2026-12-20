package proposals

import (
	"slices"
	"time"
)

// Choice is what a reviewer chose for a conflict of an op.
type Choice string

// The choices of a [Resolution].
const (
	// ChoiceKeepLive leaves the property or hunk out.
	ChoiceKeepLive Choice = "keep-live"
	// ChoiceTakeProposed applies the property, or the whole body, although
	// the stored value moved.
	ChoiceTakeProposed Choice = "take-proposed"
)

// MaxResolvedHunk is the highest hunk number a [Resolution] names, the most
// hunks one body diff gives.
const MaxResolvedHunk = 200

// Resolution is a reviewer's choice about one conflict of a pending patch. It
// belongs to the row of the op's Target.
//
// Version is the raw version of the row the reviewer resolved against. It
// covers hidden values, so like [Op.BaseVersion] it never leaves the server:
// a proposer never sees it, and a reviewer gets the caller-view validator
// instead. Any write to the row voids the resolution, because the version no
// longer matches.
//
// Resolution is a store document, like [Op]: neither is ever served to a
// client. A transport that shows resolutions (TKT-45J3MAF) maps them to its
// own type without Version.
type Resolution struct {
	// Property names the property; empty is the body.
	Property string `json:"property,omitempty"`
	// Hunk is the 1-based hunk of the body, and 0 the whole body or the
	// property.
	Hunk    int       `json:"hunk,omitempty"`
	Choice  Choice    `json:"choice"`
	Version string    `json:"version"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// sameConflict reports whether r and o are about the same conflict.
func (r Resolution) sameConflict(o Resolution) bool {
	return r.Property == o.Property && r.Hunk == o.Hunk
}

// CheckResolution validates r as [Store.ResolveOp] takes it. A take-proposed
// of one hunk is refused: the reviewer edits the body instead and takes the
// whole body.
func CheckResolution(r Resolution) error {
	if r.Choice != ChoiceKeepLive && r.Choice != ChoiceTakeProposed {
		return invalid("a resolution keeps the live value or takes the proposed one")
	}
	if r.Hunk < 0 || r.Hunk > MaxResolvedHunk || r.Hunk > 0 && r.Property != "" {
		return invalid("a resolution names a hunk of the body, 1 to %d", MaxResolvedHunk)
	}
	if r.Hunk > 0 && r.Choice == ChoiceTakeProposed {
		return invalid("take the proposed body as a whole; one hunk cannot be taken where it does not fit")
	}
	if err := CheckText("resolved property", r.Property, MaxLabelRunes); err != nil {
		return err
	}
	if err := checkRequiredText("resolved version", r.Version); err != nil {
		return err
	}
	if !r.At.IsZero() {
		return invalid("the time of a resolution is set by the store")
	}
	return checkRequiredText("reviewer", r.By)
}

// ApplyResolve records r on op seq of cs per [Store.ResolveOp]. It replaces
// an earlier resolution of the same conflict.
func ApplyResolve(cs *Changeset, seq int, revision int64, r Resolution, now time.Time) error {
	if err := CheckResolution(r); err != nil {
		return err
	}
	if cs.Status != StatusSubmitted {
		return ErrConflict
	}
	if cs.Revision != revision {
		return ErrChanged
	}
	idx, err := indexesIn(cs, []int{seq}, func(op Op) bool {
		return op.State == OpPending && !op.Erased && op.Kind == OpPatch
	})
	if err != nil {
		return err
	}
	op := cs.Ops[idx[0]]
	names := func(v Value) bool { return v.Property == r.Property }
	if r.Property == "" && op.Body == nil || r.Property != "" && !slices.ContainsFunc(op.Values, names) {
		return invalid("a resolution names a property or the body of its op")
	}
	r.At = Instant(now)
	op.Resolved = append(slices.DeleteFunc(slices.Clone(op.Resolved), r.sameConflict), r)
	ops := slices.Clone(cs.Ops)
	ops[idx[0]] = op
	cs.Ops = ops
	touch(cs, now)
	return nil
}

// withoutResolutions returns resolved without those about the properties in
// vs, and without those about the body when body is set.
func withoutResolutions(resolved []Resolution, vs []Value, body bool) []Resolution {
	out := slices.DeleteFunc(slices.Clone(resolved), func(r Resolution) bool {
		if r.Property == "" {
			return body
		}
		return slices.ContainsFunc(vs, func(v Value) bool { return v.Property == r.Property })
	})
	if len(out) == 0 {
		return nil
	}
	return out
}
