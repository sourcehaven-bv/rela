package proposals

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// The Apply functions are the state machine every backend shares. Each
// validates its input, changes cs in place and calls touch, or returns an
// error and leaves cs unchanged. A backend loads a changeset under its lock,
// calls one, and writes the result back, so the rules live in one place.
//
// Reviewers decide only submitted changesets: an open one is still being
// built. Rejecting and editing need an op whose stored state is pending; an
// op under a claim, lapsed or not, is taken over with a new claim first, so a
// slow reviewer's late completion can never land on content nobody applied.

// touch records that cs changed at now. Every change goes through it, because
// [ErrChanged] depends on the revision.
func touch(cs *Changeset, now time.Time) {
	cs.Updated = Instant(now)
	cs.Revision++
}

// requireOpen returns an error unless cs is open and belongs to p and source.
func requireOpen(cs *Changeset, p Proposer, source string) error {
	if cs.Proposer.Identity != p.Identity || cs.Source != source {
		return ErrNotFound
	}
	if cs.Status != StatusOpen {
		return ErrConflict
	}
	return nil
}

// ApplyAppend appends ops to cs per [Store.Append], except that the caller
// checks the generated ids with [CheckAppendIDs].
func ApplyAppend(cs *Changeset, p Proposer, source string, revision int64, ops []Op, now time.Time) error {
	if err := CheckOps(ops); err != nil {
		return err
	}
	if err := requireOpen(cs, p, source); err != nil {
		return err
	}
	if cs.Revision != revision {
		return ErrChanged
	}
	if len(cs.Ops)+len(ops) > MaxOps {
		return ErrLimit
	}
	if Size(cs.Ops)+Size(ops) > MaxChangesetBytes {
		return ErrLimit
	}
	next := max(LastSeq(cs.Ops), cs.SeqFloor)
	for _, op := range ops {
		next++
		op.Seq = next
		op.State = OpPending
		cs.Ops = append(cs.Ops, compactOp(op))
	}
	touch(cs, now)
	return nil
}

// ApplyRemoveLast removes the last op of cs per [Store.RemoveLast].
func ApplyRemoveLast(cs *Changeset, p Proposer, source string, revision int64, seq int, now time.Time) error {
	if err := requireOpen(cs, p, source); err != nil {
		return err
	}
	if cs.Revision != revision || seq < 1 || LastSeq(cs.Ops) != seq {
		return ErrChanged
	}
	cs.Ops = slices.DeleteFunc(slices.Clone(cs.Ops), func(op Op) bool { return op.Seq == seq })
	cs.SeqFloor = max(cs.SeqFloor, seq)
	touch(cs, now)
	return nil
}

// CheckDiscard reports whether p may discard cs per [Store.Discard].
func CheckDiscard(cs Changeset, p Proposer, source string) error { return requireOpen(&cs, p, source) }

// Check returns the error that [Store.Create] gives at this usage, or nil.
func (u Usage) Check() error {
	switch {
	case u.PerSource >= MaxOpenPerSource, u.PerIdentity >= MaxOpenPerIdentity, u.PerUser >= MaxOpenPerUser:
		return ErrLimit
	case u.Total >= MaxChangesets:
		return ErrFull
	}
	return nil
}

// CountUsage computes the [Usage] of p and source over the live changesets.
func CountUsage(live []Changeset, p Proposer, source string) Usage {
	u := Usage{Total: len(live)}
	for _, cs := range live {
		if !cs.Status.Undecided() {
			continue
		}
		if cs.Proposer.UserKey == p.UserKey && !IsSchedule(cs.Source) && !IsSchedule(source) {
			u.PerUser++
		}
		if cs.Proposer.Identity != p.Identity {
			continue
		}
		u.PerIdentity++
		if cs.Status.Live() && cs.Source == source {
			u.PerSource++
		}
	}
	return u
}

// Encode returns the JSON form that a backend stores v in. It writes <, > and
// & as they are. The default of encoding/json writes six bytes for each, so a
// value that passed the size checks would grow past them in the store.
func Encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// compactOp stores op's values in compact JSON, the form [Encode] writes them
// in, so a value reads back as stored and its size is stable.
func compactOp(op Op) Op {
	op.Values = compactValues(op.Values)
	if op.Relation != nil {
		rel := *op.Relation
		rel.Values = compactValues(rel.Values)
		op.Relation = &rel
	}
	return op
}

func compactValues(vs []Value) []Value {
	out := slices.Clone(vs)
	for i := range out {
		out[i].Base = compactJSON(out[i].Base)
		out[i].Proposed = compactJSON(out[i].Proposed)
	}
	return out
}

func compactJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var buf bytes.Buffer
	if json.Compact(&buf, raw) != nil {
		return raw
	}
	return buf.Bytes()
}

// LastSeq returns the highest seq in ops, and 0 when there are none.
func LastSeq(ops []Op) int {
	highest := 0
	for _, op := range ops {
		highest = max(highest, op.Seq)
	}
	return highest
}

// ApplyTransition moves cs per [Store.Transition]. Submitting needs at least
// one op. Withdrawing waits while a live claim is applying.
func ApplyTransition(cs *Changeset, p Proposer, from []Status, to Status, expires, now time.Time) error {
	if cs.Proposer.Identity != p.Identity {
		return ErrNotFound
	}
	if err := CheckExpires(expires, now); err != nil {
		return err
	}
	if !slices.Contains(from, cs.Status) || !CanTransition(cs.Status, to) {
		return ErrConflict
	}
	if to == StatusWithdrawn && Instant(expires).After(Instant(now).Add(MaxUnreviewedLifetime)) {
		return invalid("a withdrawn changeset expires at most %s ahead", MaxUnreviewedLifetime)
	}
	if to == StatusSubmitted && len(cs.Ops) == 0 {
		return invalid("a changeset without ops cannot be submitted")
	}
	applying := func(op Op) bool { return op.EffectiveState(now) == OpApplying }
	if to == StatusWithdrawn && slices.ContainsFunc(cs.Ops, applying) {
		return ErrConflict
	}
	cs.Status = to
	cs.Expires = Instant(expires)
	settle(cs, expires, now)
	return nil
}

// ApplyClaim claims ops per [Store.ClaimOps]. An op whose claim lapsed is
// taken over: it counts as pending.
func ApplyClaim(cs *Changeset, c Claim, now time.Time) error {
	if err := CheckClaim(c, now); err != nil {
		return err
	}
	if cs.Status != StatusSubmitted {
		return ErrConflict
	}
	idx, err := indexesIn(cs, c.Seqs, func(op Op) bool { return op.EffectiveState(now) == OpPending })
	if err != nil {
		return err
	}
	for _, i := range idx {
		cs.Ops[i].State = OpApplying
		cs.Ops[i].ClaimHash = HashToken(c.Token)
		cs.Ops[i].ClaimUntil = Instant(c.Until)
		cs.Ops[i].DecidedBy = c.By
	}
	cs.Expires = laterOf(cs.Expires, Instant(c.Until))
	touch(cs, now)
	return nil
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func earlierOf(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// usableExpiry returns expires within what [CheckExpires] allows: cut to
// [MaxLifetime], and current when expires is not after now.
func usableExpiry(expires, current, now time.Time) time.Time {
	if !Instant(expires).After(Instant(now)) {
		return current
	}
	return earlierOf(Instant(expires), Instant(now).Add(MaxLifetime))
}

// HashToken is the form a claim token is stored and compared in, so a read
// of a changeset never yields a token that completes its ops.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func holdsToken(op Op, hash string) bool {
	return op.State == OpApplying && subtle.ConstantTimeCompare([]byte(op.ClaimHash), []byte(hash)) == 1
}

// ApplyComplete records results per [Store.CompleteOps]. A claim that lapsed
// but was not taken over still completes, because its apply already
// happened, and so does one on a changeset withdrawn since.
func ApplyComplete(cs *Changeset, token string, rs []Result, expires, now time.Time) error {
	if err := CheckToken(token); err != nil {
		return err
	}
	expires = usableExpiry(expires, cs.Expires, now)
	results, err := resultMap(rs)
	if err != nil {
		return err
	}
	hash := HashToken(token)
	claimed := 0
	for _, op := range cs.Ops {
		if !holdsToken(op, hash) {
			continue
		}
		claimed++
		if _, ok := results[op.Seq]; !ok {
			return invalid("every claimed op needs a result")
		}
	}
	if claimed == 0 || claimed != len(results) {
		return ErrConflict
	}
	for i := range cs.Ops {
		if st, ok := results[cs.Ops[i].Seq]; ok {
			clearClaim(&cs.Ops[i])
			cs.Ops[i].State = st
			cs.Ops[i].Decided = Instant(now)
		}
	}
	settle(cs, expires, now)
	return nil
}

func clearClaim(op *Op) {
	op.ClaimHash = ""
	op.ClaimUntil = time.Time{}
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
	hash := HashToken(token)
	found := false
	for i := range cs.Ops {
		if !holdsToken(cs.Ops[i], hash) {
			continue
		}
		clearClaim(&cs.Ops[i])
		cs.Ops[i].State = OpPending
		cs.Ops[i].DecidedBy = ""
		found = true
	}
	if found {
		touch(cs, now)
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
	if err := CheckExpires(expires, now); err != nil {
		return err
	}
	if cs.Status != StatusSubmitted {
		return ErrConflict
	}
	idx, err := indexesIn(cs, seqs, storedPending)
	if err != nil {
		return err
	}
	for _, i := range idx {
		cs.Ops[i].State = OpRejected
		cs.Ops[i].DecidedBy = by
		cs.Ops[i].Decided = Instant(now)
	}
	settle(cs, expires, now)
	return nil
}

func storedPending(op Op) bool { return op.State == OpPending }

// ApplyEdit edits a pending op per [Store.EditOp].
func ApplyEdit(cs *Changeset, seq int, vs []Value, body *string, by string, now time.Time) error {
	if err := checkRequiredText("editor", by); err != nil {
		return err
	}
	if len(vs) == 0 && body == nil {
		return invalid("an edit changes at least one value or the body")
	}
	if cs.Status != StatusSubmitted {
		return ErrConflict
	}
	idx, err := indexesIn(cs, []int{seq}, storedPending)
	if err != nil {
		return err
	}
	edited, err := editedOp(cs.Ops[idx[0]], vs, body)
	if err != nil {
		return err
	}
	edited = compactOp(edited)
	edited.EditedBy = by
	edited.Edited = Instant(now)
	ops := slices.Clone(cs.Ops)
	ops[idx[0]] = edited
	if Size(ops) > MaxChangesetBytes {
		return ErrLimit
	}
	cs.Ops = ops
	touch(cs, now)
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
			markStale(op, now)
			changed = true
		}
		if op.Target.ID == from {
			op.Target.ID = to
			op.Renamed = op.Kind == OpCreate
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

func markStale(op *Op, now time.Time) {
	clearClaim(op)
	op.State = OpStale
	op.Decided = Instant(now)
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
		markStale(&cs.Ops[i], now)
		changed = true
	}
	if changed {
		settleKeepingExpiry(cs, now)
	}
	return changed
}

// ApplyPurge removes every op that references id per [Store.PurgeEntity]
// and reports whether cs changed. Seqs of the remaining ops are kept, and new
// ops are numbered after the highest seq ever used.
func ApplyPurge(cs *Changeset, id string, now time.Time) bool {
	kept := slices.DeleteFunc(slices.Clone(cs.Ops), func(op Op) bool { return op.References(id) })
	if len(kept) == len(cs.Ops) {
		return false
	}
	cs.SeqFloor = max(cs.SeqFloor, LastSeq(cs.Ops))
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

// MaxReservedNumber is the highest number [Store.HighestReserved] returns: 18
// digits, so the number after it still fits an int64 in every backend.
const MaxReservedNumber = 999_999_999_999_999_999

// ReservedIDs returns the generated ids that cs holds for its proposed
// creates: those of its undecided create ops while it is open or submitted. An
// expired changeset reserves nothing; the caller leaves it out.
//
// An id the proposer chose is not reserved. It could otherwise move the
// numbering of live creates before any review, and block or reveal the ids of
// other proposals. When two proposals choose one id, the apply decides.
func ReservedIDs(cs Changeset) []string {
	if !cs.Status.Live() {
		return nil
	}
	var ids []string
	for _, op := range cs.Ops {
		if op.Generated && op.Kind == OpCreate && (op.State == OpPending || op.State == OpApplying) {
			ids = append(ids, op.Target.ID)
		}
	}
	return ids
}

// CheckAppendIDs returns [ErrIDTaken] when a generated id of ops is in
// reserved or occurs twice. Ids are compared without regard to case, as the
// entity store compares them.
func CheckAppendIDs(ops []Op, reserved []string) error {
	taken := make(map[string]bool, len(reserved))
	for _, id := range reserved {
		taken[strings.ToLower(id)] = true
	}
	for _, id := range GeneratedIDs(ops) {
		id = strings.ToLower(id)
		if taken[id] {
			return ErrIDTaken
		}
		taken[id] = true
	}
	return nil
}

// GeneratedIDs returns the generated ids of the creates in ops.
func GeneratedIDs(ops []Op) []string {
	var ids []string
	for _, op := range ops {
		if op.Generated && op.Kind == OpCreate {
			ids = append(ids, op.Target.ID)
		}
	}
	return ids
}

func opEntityIDs(op Op) []string {
	if op.Relation != nil {
		return []string{op.Relation.From.ID, op.Relation.To}
	}
	return []string{op.Target.ID}
}

func indexesIn(cs *Changeset, seqs []int, ok func(Op) bool) ([]int, error) {
	idx := make([]int, 0, len(seqs))
	for _, s := range seqs {
		i := slices.IndexFunc(cs.Ops, func(op Op) bool { return op.Seq == s })
		if i < 0 || !ok(cs.Ops[i]) {
			return nil, ErrConflict
		}
		idx = append(idx, i)
	}
	return idx, nil
}

// settle derives the decided status of a submitted changeset once none of
// its ops is undecided. A changeset with no ops left keeps its status, and a
// stale one is kept for [MaxUnreviewedLifetime] at most.
func settle(cs *Changeset, expires, now time.Time) {
	touch(cs, now)
	if cs.Status != StatusSubmitted || len(cs.Ops) == 0 {
		return
	}
	if st, done := DeriveStatus(cs.Ops, now); done {
		cs.Status = st
		cs.Expires = Instant(expires)
		if st == StatusStale {
			cs.Expires = earlierOf(cs.Expires, Instant(now).Add(MaxUnreviewedLifetime))
		}
	}
}

func settleKeepingExpiry(cs *Changeset, now time.Time) {
	settle(cs, cs.Expires, now)
}
