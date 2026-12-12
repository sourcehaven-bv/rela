package proposals

import (
	"slices"
	"time"
)

// The Apply functions are the state machine every backend shares. Each
// validates its input, changes cs in place and sets Updated, or returns an
// error and leaves cs unchanged. A backend loads a changeset under its lock,
// calls one, and writes the result back, so the rules live in one place.

// ApplyAppend appends ops to cs per [Store.Append].
func ApplyAppend(cs *Changeset, p Proposer, source string, ops []Op, now time.Time) error {
	if err := CheckOps(ops); err != nil {
		return err
	}
	if cs.Status != StatusOpen || cs.Proposer.Identity != p.Identity || cs.Source != source {
		return ErrConflict
	}
	if len(cs.Ops)+len(ops) > MaxOps {
		return ErrLimit
	}
	if Size(cs.Ops)+Size(ops) > MaxChangesetBytes {
		return ErrLimit
	}
	next := len(cs.Ops)
	for _, op := range ops {
		next++
		op.Seq = next
		op.State = OpPending
		cs.Ops = append(cs.Ops, op)
	}
	cs.Updated = Instant(now)
	return nil
}

// ApplyTransition moves cs per [Store.Transition].
func ApplyTransition(cs *Changeset, from []Status, to Status, expires, now time.Time) error {
	if err := CheckExpires(expires, now); err != nil {
		return err
	}
	if !slices.Contains(from, cs.Status) || !CanTransition(cs.Status, to) {
		return ErrConflict
	}
	cs.Status = to
	cs.Expires = Instant(expires)
	cs.Updated = Instant(now)
	return nil
}

// ApplyClaim claims ops per [Store.ClaimOps].
func ApplyClaim(cs *Changeset, c Claim, now time.Time) error {
	if err := CheckClaim(c, now); err != nil {
		return err
	}
	if !cs.Status.Live() {
		return ErrConflict
	}
	idx, err := pendingIndexes(cs, c.Seqs, now)
	if err != nil {
		return err
	}
	for _, i := range idx {
		cs.Ops[i].State = OpApplying
		cs.Ops[i].ClaimToken = c.Token
		cs.Ops[i].ClaimUntil = Instant(c.Until)
		cs.Ops[i].DecidedBy = c.By
	}
	cs.Updated = Instant(now)
	return nil
}

// ApplyComplete records results per [Store.CompleteOps]. A claim that lapsed
// but was not taken over still completes: its apply already happened.
func ApplyComplete(cs *Changeset, token string, rs []Result, expires, now time.Time) error {
	if err := CheckToken(token); err != nil {
		return err
	}
	results, err := resultMap(rs)
	if err != nil {
		return err
	}
	claimed := 0
	for _, op := range cs.Ops {
		if op.State == OpApplying && op.ClaimToken == token {
			claimed++
			if _, ok := results[op.Seq]; !ok {
				return invalid("every claimed op needs a result")
			}
		}
	}
	if claimed == 0 || claimed != len(results) {
		return ErrConflict
	}
	for i := range cs.Ops {
		if st, ok := results[cs.Ops[i].Seq]; ok {
			cs.Ops[i].State = st
			cs.Ops[i].ClaimToken = ""
			cs.Ops[i].ClaimUntil = time.Time{}
			cs.Ops[i].Decided = Instant(now)
		}
	}
	settle(cs, expires, now)
	return nil
}

func resultMap(rs []Result) (map[int]OpState, error) {
	if len(rs) == 0 {
		return nil, invalid("name at least one result")
	}
	out := make(map[int]OpState, len(rs))
	for _, r := range rs {
		if r.State != OpAccepted && r.State != OpRejected && r.State != OpStale {
			return nil, invalid("a result is accepted, rejected or stale")
		}
		if _, dup := out[r.Seq]; dup {
			return nil, invalid("each op has one result")
		}
		out[r.Seq] = r.State
	}
	return out, nil
}

// ApplyRelease returns claimed ops to pending per [Store.ReleaseOps]. It
// reports whether any op carried token.
func ApplyRelease(cs *Changeset, token string, now time.Time) (bool, error) {
	if err := CheckToken(token); err != nil {
		return false, err
	}
	found := false
	for i := range cs.Ops {
		if cs.Ops[i].State != OpApplying || cs.Ops[i].ClaimToken != token {
			continue
		}
		cs.Ops[i].State = OpPending
		cs.Ops[i].ClaimToken = ""
		cs.Ops[i].ClaimUntil = time.Time{}
		cs.Ops[i].DecidedBy = ""
		found = true
	}
	if found {
		cs.Updated = Instant(now)
	}
	return found, nil
}

// ApplyReject rejects ops per [Store.RejectOps].
func ApplyReject(cs *Changeset, seqs []int, by string, expires, now time.Time) error {
	if err := checkSeqs(seqs); err != nil {
		return err
	}
	if err := checkRequiredText("reviewer", by); err != nil {
		return err
	}
	if !cs.Status.Live() {
		return ErrConflict
	}
	idx, err := pendingIndexes(cs, seqs, now)
	if err != nil {
		return err
	}
	for _, i := range idx {
		cs.Ops[i].State = OpRejected
		cs.Ops[i].ClaimToken = ""
		cs.Ops[i].ClaimUntil = time.Time{}
		cs.Ops[i].DecidedBy = by
		cs.Ops[i].Decided = Instant(now)
	}
	settle(cs, expires, now)
	return nil
}

// ApplyEdit edits a pending op per [Store.EditOp].
func ApplyEdit(cs *Changeset, seq int, vs []Value, body *string, by string, now time.Time) error {
	if err := checkRequiredText("editor", by); err != nil {
		return err
	}
	if len(vs) == 0 && body == nil {
		return invalid("an edit changes at least one value or the body")
	}
	if !cs.Status.Live() {
		return ErrConflict
	}
	idx, err := pendingIndexes(cs, []int{seq}, now)
	if err != nil {
		return err
	}
	edited, err := editedOp(cs.Ops[idx[0]], vs, body)
	if err != nil {
		return err
	}
	edited.EditedBy = by
	edited.Edited = Instant(now)
	ops := slices.Clone(cs.Ops)
	ops[idx[0]] = edited
	if Size(ops) > MaxChangesetBytes {
		return ErrLimit
	}
	cs.Ops = ops
	cs.Updated = Instant(now)
	return nil
}

func editedOp(op Op, vs []Value, body *string) (Op, error) {
	target := &op.Values
	if op.Relation != nil {
		rel := *op.Relation
		rel.Values = slices.Clone(rel.Values)
		op.Relation = &rel
		target = &rel.Values
	} else {
		op.Values = slices.Clone(op.Values)
	}
	for _, v := range vs {
		i := slices.IndexFunc(*target, func(have Value) bool { return have.Property == v.Property })
		if i < 0 {
			return Op{}, invalid("an edit names properties the op already has")
		}
		(*target)[i].Proposed = v.Proposed
		(*target)[i].Unset = v.Unset
	}
	if err := CheckValues(*target); err != nil {
		return Op{}, err
	}
	if body != nil {
		if op.Body == nil {
			return Op{}, invalid("an edit changes the body only of an op that proposes one")
		}
		op.Body = &Text{Base: op.Body.Base, Proposed: *body}
		if err := checkBody(op.Body); err != nil {
			return Op{}, err
		}
	}
	return op, nil
}

// ApplyRename rewrites references per [Store.RenameEntity] and reports
// whether cs changed.
func ApplyRename(cs *Changeset, from, to string, now time.Time) bool {
	changed := false
	for i := range cs.Ops {
		op := &cs.Ops[i]
		if op.Kind == OpCreate && op.Target.ID == to && op.EffectiveState(now) == OpPending {
			op.State = OpStale
			op.Decided = Instant(now)
			changed = true
		}
		if op.Target.ID == from {
			op.Target.ID = to
			changed = true
		}
		if op.Relation != nil {
			changed = renameRelation(op, from, to) || changed
		}
	}
	if changed {
		settleKeepingExpiry(cs, now)
	}
	return changed
}

func renameRelation(op *Op, from, to string) bool {
	if op.Relation.From.ID != from && op.Relation.To != from {
		return false
	}
	rel := *op.Relation
	if rel.From.ID == from {
		rel.From.ID = to
	}
	if rel.To == from {
		rel.To = to
	}
	op.Relation = &rel
	return true
}

// ApplyMarkStale marks pending ops that reference id stale per
// [Store.MarkStale] and reports whether cs changed.
func ApplyMarkStale(cs *Changeset, id string, now time.Time) bool {
	changed := false
	for i := range cs.Ops {
		if !cs.Ops[i].References(id) || cs.Ops[i].EffectiveState(now) != OpPending {
			continue
		}
		cs.Ops[i].State = OpStale
		cs.Ops[i].ClaimToken = ""
		cs.Ops[i].ClaimUntil = time.Time{}
		cs.Ops[i].Decided = Instant(now)
		changed = true
	}
	if changed {
		settleKeepingExpiry(cs, now)
	}
	return changed
}

// ApplyPurge removes every op that references id per [Store.PurgeEntity]
// and reports whether cs changed. Seqs of the remaining ops are kept.
func ApplyPurge(cs *Changeset, id string, now time.Time) bool {
	kept := slices.DeleteFunc(slices.Clone(cs.Ops), func(op Op) bool { return op.References(id) })
	if len(kept) == len(cs.Ops) {
		return false
	}
	cs.Ops = kept
	settleKeepingExpiry(cs, now)
	return true
}

// EntityRefs returns the entity ids cs's ops reference, each once, and for
// each whether an undecided op (pending or applying) references it. It does
// not depend on the time, so a backend can store it.
func EntityRefs(cs Changeset) map[string]bool {
	refs := map[string]bool{}
	for _, op := range cs.Ops {
		pending := op.State == OpPending || op.State == OpApplying
		for _, id := range opEntityIDs(op) {
			refs[id] = refs[id] || pending
		}
	}
	return refs
}

func opEntityIDs(op Op) []string {
	if op.Relation != nil {
		return []string{op.Relation.From.ID, op.Relation.To}
	}
	return []string{op.Target.ID}
}

func pendingIndexes(cs *Changeset, seqs []int, now time.Time) ([]int, error) {
	idx := make([]int, 0, len(seqs))
	for _, s := range seqs {
		i := slices.IndexFunc(cs.Ops, func(op Op) bool { return op.Seq == s })
		if i < 0 || cs.Ops[i].EffectiveState(now) != OpPending {
			return nil, ErrConflict
		}
		idx = append(idx, i)
	}
	return idx, nil
}

func settle(cs *Changeset, expires, now time.Time) {
	cs.Updated = Instant(now)
	if st, done := DeriveStatus(cs.Ops, now); done && cs.Status.Live() {
		cs.Status = st
		cs.Expires = Instant(expires)
	}
}

func settleKeepingExpiry(cs *Changeset, now time.Time) {
	settle(cs, cs.Expires, now)
}
