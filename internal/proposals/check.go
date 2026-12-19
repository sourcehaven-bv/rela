package proposals

import (
	"bytes"
	"cmp"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

var idPattern = regexp.MustCompile(`^CS-[A-Z0-9]{6,16}$`)

// tokenPattern is the shape of a claim token: long enough to be unguessable
// when the caller draws it at random, and plain enough to store anywhere.
var tokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)

// CheckID validates a changeset id: CS- then 6 to 16 of A-Z and 0-9.
func CheckID(id string) error {
	if !idPattern.MatchString(id) {
		return invalid("changeset id must be CS- followed by 6 to 16 uppercase letters or digits")
	}
	return nil
}

// CheckToken validates a claim token.
func CheckToken(token string) error {
	if !tokenPattern.MatchString(token) {
		return invalid("claim token must be 22 to 64 of A-Z, a-z, 0-9, '_' or '-'")
	}
	return nil
}

// CheckText validates text shown in lists next to other people's work: valid
// UTF-8 of at most limit runes, without control characters (CR, LF, tab,
// U+0085 and U+2028 included) and without Unicode bidi controls.
func CheckText(field, s string, limit int) error {
	if !utf8.ValidString(s) {
		return invalid("%s must be valid UTF-8", field)
	}
	if utf8.RuneCountInString(s) > limit {
		return invalid("%s must be at most %d characters", field, limit)
	}
	for _, r := range s {
		if unicode.IsControl(r) || isBidiControl(r) || r == '\u2028' || r == '\u2029' {
			return invalid("%s must not contain control characters", field)
		}
	}
	return nil
}

func isBidiControl(r rune) bool {
	return (r >= '\u202A' && r <= '\u202E') || (r >= '\u2066' && r <= '\u2069') || r == '\u200E' || r == '\u200F'
}

func checkRequiredText(field, s string) error {
	if s == "" {
		return invalid("%s must be non-empty", field)
	}
	return CheckText(field, s, MaxLabelRunes)
}

// CheckProposer validates p: a non-empty identity and user key, and labels per
// [CheckText]. Without a user key an erasure could not find the changeset.
func CheckProposer(p Proposer) error {
	if err := checkRequiredText("proposer identity", p.Identity); err != nil {
		return err
	}
	if err := CheckUserKey(p.UserKey); err != nil {
		return err
	}
	if err := CheckText("proposer user", p.User, MaxLabelRunes); err != nil {
		return err
	}
	return CheckText("proposer tool", p.Tool, MaxLabelRunes)
}

// CheckUserKey validates a [Proposer.UserKey].
func CheckUserKey(key string) error { return checkRequiredText("proposer user key", key) }

// CheckChangeset validates the fields of a changeset passed to
// [Store.Create]: its id, proposer, labels, note and expiry. It must carry
// no ops and is created open.
func CheckChangeset(cs Changeset, now time.Time) error {
	if err := CheckID(cs.ID); err != nil {
		return err
	}
	if err := CheckProposer(cs.Proposer); err != nil {
		return err
	}
	if err := checkRequiredText("source", cs.Source); err != nil {
		return err
	}
	if err := CheckText("model", cs.Model, MaxLabelRunes); err != nil {
		return err
	}
	if err := CheckText("note", cs.Note, MaxNoteRunes); err != nil {
		return err
	}
	if len(cs.Ops) != 0 {
		return invalid("a new changeset carries no ops; append them")
	}
	return CheckExpires(cs.Expires, now)
}

// CheckExpires validates an expiry: after now, and at most [MaxLifetime]
// ahead.
func CheckExpires(expires, now time.Time) error {
	if !Instant(expires).After(Instant(now)) {
		return invalid("expiry must be after now")
	}
	if Instant(expires).After(Instant(now).Add(MaxLifetime)) {
		return invalid("expiry must be at most %s ahead", MaxLifetime)
	}
	return nil
}

// CheckRename validates the ids of a rename: two different, non-empty
// entity ids.
func CheckRename(from, to string) error {
	if err := CheckEntityID(from); err != nil {
		return err
	}
	if err := CheckEntityID(to); err != nil {
		return err
	}
	if from == to {
		return invalid("a rename needs two different ids")
	}
	return nil
}

// CheckEntityID validates a bare entity id passed to a hook.
func CheckEntityID(id string) error {
	ref, err := entity.ParseRef(id)
	if err != nil || id == "" || ref.String() != id || ref.Face != entity.ImplicitFace {
		return invalid("an entity id must be a bare canonical id")
	}
	return nil
}

// CheckEntityRef validates the address of an entity, or of one face of it, that is
// passed to a hook.
func CheckEntityRef(ref entity.Ref) error {
	if ref.ID == "" {
		return invalid("an entity reference needs an id")
	}
	return checkRef(ref)
}

// CheckMoveFaces validates the input of [Upkeep.MoveFaces].
func CheckMoveFaces(id string, moves map[entity.Face]entity.Face) error {
	if len(moves) == 0 {
		return invalid("a move needs a face to move")
	}
	for from, to := range moves {
		if from == to {
			return invalid("a move needs two different faces")
		}
		if err := CheckEntityRef(entity.Ref{ID: id, Face: from}); err != nil {
			return err
		}
		if err := CheckEntityRef(entity.Ref{ID: id, Face: to}); err != nil {
			return err
		}
	}
	return nil
}

// CheckRelationKey validates the key of a relation that is passed to a hook.
func CheckRelationKey(key entity.RelationKey) error {
	return checkRelationOp(Op{Kind: OpUnrelate, Relation: &Relation{Type: key.Type, From: key.Tail(), To: key.To}})
}

// CheckOps validates ops passed to [Store.Append]: at least one, each per
// [CheckOp]. Seq, state, claim, decision and erasure fields are set by the store
// and must be zero.
func CheckOps(ops []Op) error {
	if len(ops) == 0 {
		return invalid("append needs at least one op")
	}
	for i := range ops {
		if err := CheckOp(ops[i]); err != nil {
			return err
		}
	}
	return nil
}

// CheckOp validates the shape of one proposed op.
func CheckOp(op Op) error {
	if op.Seq != 0 || op.State != "" || op.ClaimHash != "" || op.DecidedBy != "" || op.EditedBy != "" ||
		!op.ClaimUntil.IsZero() || !op.Decided.IsZero() || !op.Edited.IsZero() {

		return invalid("seq, state, claim, decision and edit fields are set by the store")
	}
	if len(op.Resolved) > 0 {
		return invalid("resolutions are set by a reviewer")
	}
	if op.Erased || op.TargetErased || op.ErasedBytes != 0 || op.SizeShift != 0 ||
		op.Relation != nil && (op.Relation.FromErased || op.Relation.ToErased) {

		return invalid("the fields of an erasure are set by the store")
	}
	if op.AddsFace && op.Kind != OpCreate {
		return invalid("only a create adds a content state")
	}
	if op.Origin < 0 || op.Origin > 0 && op.Kind != OpPatch {
		return invalid("only a patch builds on an earlier create")
	}
	if r := op.Relation; r != nil && (r.FromOrigin < 0 || r.ToOrigin < 0 ||
		r.FromOrigin+r.ToOrigin > 0 && op.Kind != OpRelate) {

		return invalid("only a new relation builds on an earlier create")
	}
	if err := checkOpShape(op); err != nil {
		return err
	}
	if len(op.Warnings) > MaxWarnings {
		return invalid("an op carries at most %d warnings", MaxWarnings)
	}
	for _, w := range op.Warnings {
		if err := checkWarning(w); err != nil {
			return err
		}
	}
	return CheckText("base version", op.BaseVersion, MaxLabelRunes)
}

// checkOrigins checks that each origin of op, the last of ops, names an earlier
// create of the row that op is on. It returns [ErrChanged] for a create that was
// erased: the revision does not show that, so the caller could not know.
func checkOrigins(ops []Op) error {
	op := ops[len(ops)-1]
	if r := op.Relation; r != nil {
		to := entity.Ref{ID: r.To, Face: entity.ImplicitFace}
		return cmp.Or(checkOrigin(ops, r.FromOrigin, r.From), checkOrigin(ops, r.ToOrigin, to))
	}
	return checkOrigin(ops, op.Origin, op.Target)
}

func checkOrigin(ops []Op, origin int, ref entity.Ref) error {
	if origin == 0 {
		return nil
	}
	i := slices.IndexFunc(ops[:len(ops)-1], func(op Op) bool { return op.Seq == origin && op.Kind == OpCreate })
	switch {
	case i < 0:
		return invalid("an op builds on an earlier create of the same changeset")
	case ops[i].TargetErased:
		return ErrChanged
	case ops[i].Target != ref && (ops[i].Target.ID != ref.ID || !ref.Face.IsImplicit()):
		return invalid("an op builds on a create of its own row")
	}
	return nil
}

func checkOpShape(op Op) error {
	switch op.Kind {
	case OpCreate, OpPatch, OpDelete:
		if op.Relation != nil {
			return invalid("a %s op has no relation", op.Kind)
		}
		if op.Target.ID == "" {
			return invalid("a %s op needs a target", op.Kind)
		}
		if err := checkRequiredText("type", op.Type); err != nil {
			return err
		}
		if err := checkRef(op.Target); err != nil {
			return err
		}
		if op.Kind == OpDelete && (len(op.Values) > 0 || op.Body != nil) {
			return invalid("a delete op carries no values or body")
		}
		if op.Kind == OpPatch && len(op.Values) == 0 && op.Body == nil {
			return invalid("a patch op changes at least one value or the body")
		}
		if err := checkBody(op.Body); err != nil {
			return err
		}
		return CheckValues(op.Values)
	case OpRelate, OpUnrelate:
		return checkRelationOp(op)
	default:
		return invalid("op kind must be create, patch, delete, relate or unrelate")
	}
}

func checkRelationOp(op Op) error {
	if op.Relation == nil || op.Target.ID != "" || op.Type != "" || len(op.Values) > 0 {
		return invalid("a %s op carries only a relation", op.Kind)
	}
	if err := checkRelationBody(op); err != nil {
		return err
	}
	r := op.Relation
	if r.From.ID == "" || r.To == "" {
		return invalid("a relation needs a source and a target")
	}
	if err := checkRequiredText("relation type", r.Type); err != nil {
		return err
	}
	if err := checkRef(r.From); err != nil {
		return err
	}
	if to, err := entity.ParseRef(r.To); err != nil || to.String() != r.To || to.Face != entity.ImplicitFace {
		return invalid("a relation target is a bare entity id")
	}
	if op.Kind == OpUnrelate && len(r.Values) > 0 {
		return invalid("an unrelate op carries no relation values")
	}
	return CheckValues(r.Values)
}

func checkRelationBody(op Op) error {
	switch {
	case op.Body == nil:
		return nil
	case op.Kind == OpUnrelate:
		return invalid("an unrelate op carries no body")
	case op.Body.Base != "":
		return invalid("the body of a new relation has no base")
	}
	return checkBody(op.Body)
}

func checkRef(r entity.Ref) error {
	if _, err := r.MarshalText(); err != nil {
		return invalid("an entity reference must be canonical")
	}
	return nil
}

func checkBody(b *Text) error {
	if b == nil {
		return nil
	}
	if len(b.Base) > MaxTextBytes || len(b.Proposed) > MaxTextBytes {
		return invalid("a body is at most %d bytes", MaxTextBytes)
	}
	if !utf8.ValidString(b.Base) || !utf8.ValidString(b.Proposed) {
		return invalid("a body must be valid UTF-8")
	}
	if strings.ContainsRune(b.Base, 0) || strings.ContainsRune(b.Proposed, 0) {
		return invalid("a body must not contain NUL")
	}
	return nil
}

// CheckValues validates property values: at most [MaxValues], each property
// named once, each value valid JSON in UTF-8 of at most [MaxValueBytes], and an unset
// value without a proposed side.
func CheckValues(vs []Value) error {
	if len(vs) > MaxValues {
		return invalid("at most %d values", MaxValues)
	}
	seen := make(map[string]bool, len(vs))
	for _, v := range vs {
		if err := checkRequiredText("property", v.Property); err != nil {
			return err
		}
		if seen[v.Property] {
			return invalid("a property is named once per op")
		}
		seen[v.Property] = true
		if err := checkJSON(v.Base); err != nil {
			return err
		}
		if v.Unset != (len(v.Proposed) == 0) {
			return invalid("a value either proposes a JSON value or is unset")
		}
		if err := checkJSON(v.Proposed); err != nil {
			return err
		}
	}
	return nil
}

func checkJSON(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	if len(raw) > MaxValueBytes {
		return invalid("a value is at most %d bytes", MaxValueBytes)
	}
	if !utf8.Valid(raw) {
		return invalid("a value must be valid UTF-8")
	}
	if !json.Valid(raw) {
		return invalid("a value must be valid JSON")
	}
	if bytes.Contains(bytes.ToLower(raw), []byte(`\u0000`)) || bytes.IndexByte(raw, 0) >= 0 {
		return invalid("a value must not contain NUL")
	}
	return nil
}

// CheckClaim validates a claim: at least one seq, each named once, an
// identity, a token per [CheckToken] and an expiry after now.
func CheckClaim(c Claim, now time.Time) error {
	if err := checkSeqs(c.Seqs); err != nil {
		return err
	}
	if err := checkRequiredText("claimant", c.By); err != nil {
		return err
	}
	if err := CheckToken(c.Token); err != nil {
		return err
	}
	if !Instant(c.Until).After(Instant(now)) {
		return invalid("claim expiry must be after now")
	}
	if Instant(c.Until).After(Instant(now).Add(MaxClaim)) {
		return invalid("a claim lasts at most %s", MaxClaim)
	}
	return nil
}

func checkSeqs(seqs []int) error {
	if len(seqs) == 0 {
		return invalid("name at least one op")
	}
	seen := make(map[int]bool, len(seqs))
	for _, s := range seqs {
		if s < 1 || seen[s] {
			return invalid("ops are named once each by a positive seq")
		}
		seen[s] = true
	}
	return nil
}

func checkWarning(w Warning) error {
	if w.Code == "" {
		return invalid("a warning has a code")
	}
	if err := CheckText("warning code", w.Code, MaxLabelRunes); err != nil {
		return err
	}
	if err := CheckText("warning path", w.Path, MaxLabelRunes); err != nil {
		return err
	}
	return CheckText("warning", w.Detail, MaxNoteRunes)
}
