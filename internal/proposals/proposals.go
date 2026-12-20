// Package proposals holds changesets: writes that an automated writer (an AI
// script, an MCP client) proposes instead of making, until a person accepts
// or rejects them (DEC-IVGE7QW).
//
// # Outside the graph
//
// A changeset is not graph content. Nothing in it is searchable, shown in a
// view or seen by automations until a reviewer accepts it, and then the
// ordinary write path applies it as the reviewer. That is the point: content
// an AI wrote, possibly under a prompt injection, stays out of everyone
// else's reads until a person has looked at it.
//
// # What the store does and does not do
//
// The store validates shape and size, enforces the caps atomically and keeps
// the lifecycle consistent. It does no authorization: the service in front of
// it decides who may propose, read, edit and decide. The writes of a proposer
// ([Store.Append], [Store.RemoveLast], [Store.Discard], [Store.Transition])
// still match its identity, so one proposer cannot change another's changeset
// when a caller forgets to check. A changeset of someone else, an expired one
// and a missing one all answer [ErrNotFound].
//
// # Untrusted content
//
// Values and bodies are what an automated writer wrote. The store bounds
// their size and refuses NUL, but keeps bidi controls and other characters
// that right-to-left text needs. A screen that shows proposed content must
// make bidi controls visible, so a reviewer approves what gets applied.
//
// # Time
//
// Every method takes the evaluation instant `now` from its caller, so one fake
// clock drives every backend. A changeset is live while now is before its
// Expires. Expired changesets are filtered out of every read and removed by
// later writes; there is no reaper.
//
// # Backends
//
// Implementations live in subpackages and are selected at wiring time
// (internal/appbuild). Every implementation must pass proposalstest.RunAll.
package proposals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
)

// Caps every backend enforces. They bound what a flooding writer can store.
const (
	// MaxOps is the number of ops one changeset holds.
	MaxOps = 200
	// MaxOpenPerSource is the number of open or submitted changesets one
	// proposer identity holds per source.
	MaxOpenPerSource = 20
	// MaxOpenPerIdentity is the number of undecided changesets (open,
	// submitted, withdrawn or stale: see [Status.Undecided]) one
	// proposer identity holds across all its sources, so varying the source
	// label cannot fill the store.
	MaxOpenPerIdentity = 100
	// MaxOpenPerUser is the same for one user, see [Proposer.UserKey]. A user
	// has an identity per client and per set of scopes, so it is above
	// [MaxOpenPerIdentity], and varying those cannot fill the store either.
	// Scheduled tasks share a system user, so they are not counted: one task
	// that proposes too much must not stop the others, and each has its own
	// identity.
	MaxOpenPerUser = 300
	// MaxChangesets is the number of live changesets the whole store holds.
	MaxChangesets = 2000
	// MaxValueBytes is the largest JSON value of one property, base or
	// proposed.
	MaxValueBytes = 16 << 10
	// MaxTextBytes is the largest body text, base or proposed.
	MaxTextBytes = 256 << 10
	// MaxChangesetBytes bounds the sum of [Op.Size] over one changeset.
	MaxChangesetBytes = 2 << 20
	// MaxValues is the number of property values one op or relation carries.
	MaxValues = 100
	// MaxWarnings is the number of validation warnings one op carries.
	MaxWarnings = 20
	// MaxNoteRunes is the longest changeset note and the longest warning.
	MaxNoteRunes = 500
	// MaxLabelRunes is the longest source, model, identity, user or tool.
	MaxLabelRunes = 128
	// MaxPage is the largest page [Store.List] returns.
	MaxPage = 200
	// MaxClaim is the longest a claim may hold ops before it lapses.
	MaxClaim = time.Hour
	// MaxLifetime is the furthest ahead an expiry may be set, so copied
	// entity content cannot be kept without end.
	MaxLifetime = 366 * 24 * time.Hour
	// MaxUnreviewedLifetime is the longest a withdrawn or stale changeset is
	// kept. It counts against its proposer's cap until it expires.
	MaxUnreviewedLifetime = 7 * 24 * time.Hour
)

var (
	// ErrNotFound reports a changeset that does not exist or has expired, and
	// to a proposer also one that is not its own.
	ErrNotFound = errors.New("proposals: changeset not found")
	// ErrConflict reports a write whose precondition no longer holds: a
	// status not in the allowed set, an op that is not pending, or a claim
	// token that does not match.
	ErrConflict = errors.New("proposals: changeset changed")
	// ErrChanged reports that an open changeset is not at the revision the
	// caller expected. The caller reads the changeset again, and plans again.
	ErrChanged = errors.New("proposals: the changeset was changed meanwhile")
	// ErrLimit reports a write past a cap of one proposer or one changeset.
	ErrLimit = errors.New("proposals: limit reached")
	// ErrFull reports a store that already holds [MaxChangesets] live
	// changesets. The message names no proposer.
	ErrFull = errors.New("proposals: changeset store is full")
	// ErrIDTaken reports an appended create whose generated id another
	// proposal holds. The caller allocates another id and tries again.
	ErrIDTaken = errors.New("proposals: the id is held by another proposal")
	// ErrInvalid reports invalid input; the wrapped message names the rule,
	// never the value.
	ErrInvalid = errors.New("proposals: invalid input")
)

// Status is where a changeset is in its life.
type Status string

// The statuses. Accepted, rejected and partial are derived from the op
// states once no op is pending or applying; see [CanTransition].
const (
	StatusOpen      Status = "open"
	StatusSubmitted Status = "submitted"
	StatusWithdrawn Status = "withdrawn"
	StatusAccepted  Status = "accepted"
	StatusRejected  Status = "rejected"
	StatusPartial   Status = "partial"
	// StatusStale is a changeset whose ops all went stale: no reviewer
	// accepted or rejected any of them.
	StatusStale Status = "stale"
)

// Statuses returns every status.
func Statuses() []Status {
	return []Status{
		StatusOpen, StatusSubmitted, StatusWithdrawn, StatusAccepted, StatusRejected, StatusPartial, StatusStale,
	}
}

// Live reports whether s still takes decisions: open or submitted.
func (s Status) Live() bool { return s == StatusOpen || s == StatusSubmitted }

// Undecided reports whether no reviewer has accepted or rejected anything in
// the changeset: it is live, withdrawn or stale. A proposer cannot free room
// under [MaxOpenPerIdentity] by withdrawing. It can do so only by [Store.Discard] of a changeset it never
// submitted, which nobody was asked to review and which leaves nothing stored.
// One source can use up its identity's room; other identities keep theirs.
func (s Status) Undecided() bool {
	return s.Live() || s == StatusWithdrawn || s == StatusStale
}

// CanTransition reports whether [Store.Transition] may move a changeset from
// from to to. Only the proposer's own moves are here; the decided statuses
// are derived by [Store.CompleteOps] and [Store.RejectOps]. A stale changeset can
// be withdrawn like a submitted one, because nobody decided on it.
func CanTransition(from, to Status) bool {
	switch to {
	case StatusSubmitted:
		return from == StatusOpen
	case StatusWithdrawn:
		return from == StatusOpen || from == StatusSubmitted || from == StatusStale
	default:
		return false
	}
}

// OpKind names the write an op proposes; it decides which of Target,
// Values, Body and Relation [CheckOp] requires.
type OpKind string

// The op kinds.
const (
	OpCreate   OpKind = "create"
	OpPatch    OpKind = "patch"
	OpDelete   OpKind = "delete"
	OpRelate   OpKind = "relate"
	OpUnrelate OpKind = "unrelate"
)

// OpState is where one op is in review.
type OpState string

// The op states. Applying is a reviewer's claim that has not yet completed;
// a claim past its expiry reads as pending again.
const (
	OpPending  OpState = "pending"
	OpApplying OpState = "applying"
	OpAccepted OpState = "accepted"
	OpRejected OpState = "rejected"
	OpStale    OpState = "stale"
)

// Proposer says who proposed a changeset.
type Proposer struct {
	// Identity is the key that the caps and the writes of a proposer match on.
	Identity string `json:"identity"`
	// UserKey names the user behind the identity, whatever client or scopes it
	// proposes with. [Upkeep.PurgeProposer] and [MaxOpenPerUser] match on it.
	UserKey string `json:"user_key"`
	// User and Tool are shown to reviewers.
	User string `json:"user,omitempty"`
	Tool string `json:"tool,omitempty"`
}

// Value is one property of an op. Base is the value the proposer could see
// when it proposed, or null when unset or for a create. Proposed is the new
// value; Unset proposes removing the property, and then Proposed is empty.
type Value = PropertyChange[json.RawMessage]

// PropertyChange holds either stored JSON or decoded values for export.
type PropertyChange[T any] struct {
	Property string `json:"property" yaml:"property"`
	Base     T      `json:"base,omitempty" yaml:"base,omitempty"`
	Proposed T      `json:"proposed,omitempty" yaml:"proposed,omitempty"`
	Unset    bool   `json:"unset,omitempty" yaml:"unset,omitempty"`
}

// Text is a proposed body. Both sides are kept whole; hunks are computed when
// a changeset is shown, so the stored form does not depend on a diff
// algorithm.
type Text struct {
	Base     string `json:"base"`
	Proposed string `json:"proposed"`
}

// Relation is the relation of a relate or unrelate op. From is a [entity.Ref]
// because a content-scoped relation belongs to one face of its source. To is
// an entity id: a relation's target is always the entity, never one face.
type Relation struct {
	Type   string     `json:"type"`
	From   entity.Ref `json:"from,omitzero"`
	To     string     `json:"to,omitempty"`
	Values []Value    `json:"values,omitempty"`
	// FromOrigin and ToOrigin are [Op.Origin] for the two ends of a new relation.
	FromOrigin int `json:"from_origin,omitempty"`
	ToOrigin   int `json:"to_origin,omitempty"`
	// FromErased and ToErased report that [Upkeep.EraseEntity] took out the id of
	// that end, which is then empty and matches no entity again.
	FromErased bool `json:"from_erased,omitempty"`
	ToErased   bool `json:"to_erased,omitempty"`
}

// Erasure is what [Upkeep.EraseEntity] leaves on an op. The state of the op does
// not tell that it was erased, because the proposer sees the state.
type Erasure struct {
	// Erased reports that the content went.
	Erased bool `json:"erased,omitempty"`
	// TargetErased reports that the id of the target went too. For a relation
	// see [Relation.FromErased].
	TargetErased bool `json:"target_erased,omitempty"`
	// ErasedBytes is how much [Op.Size] lost, so that the caps count the same.
	ErasedBytes int `json:"erased_bytes,omitempty"`
	// SizeShift is how many bytes [Op.Size] lost to [Upkeep.RenameEntity] and
	// [Upkeep.MoveFaces]. It is negative when an id or a face got longer. So the
	// caps count the same, and the proposer cannot tell that a hidden row moved.
	SizeShift int `json:"size_shift,omitempty"`
}

// Warning is a validation warning of an op. It is kept in parts, so a reviewer
// can be shown only the warnings whose Path is a property they may see.
type Warning struct {
	Code   string `json:"code"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Op is one proposed write. It is a store document, never served to a client
// as is: BaseVersion and [Resolution.Version] must stay on the server.
//
// Target is the entity a create, patch or delete acts on; a create's id is
// allocated when it is proposed, so later ops can refer to it. Type is the
// entity type for those kinds. BaseVersion is the opaque version of the
// target the proposer saw, for patch and delete. Relation is set exactly for
// relate and unrelate. The Body of a relate is that of the new relation, so it
// has no base.
type Op struct {
	Seq    int        `json:"seq"`
	Kind   OpKind     `json:"kind"`
	Target entity.Ref `json:"target,omitzero"`
	Type   string     `json:"type,omitempty"`
	Values []Value    `json:"values,omitempty"`
	Body   *Text      `json:"body,omitempty"`
	// BaseVersion identifies the rows a delete removes. It is a plain hash of
	// every stored value, hidden ones included, so it never leaves the server.
	BaseVersion string `json:"base_version,omitempty"`
	// Generated reports that rela chose the id of a create. Only a generated
	// id is reserved, see [ReservedIDs].
	Generated bool `json:"generated,omitempty"`
	// Origin is the seq of the earlier create in this changeset that a patch
	// changes, and 0 when the patch is on a stored row. The planner knows it; an id
	// alone does not tell, because a rename can give a stored entity that id.
	Origin int `json:"origin,omitempty"`
	// AddsFace reports that a create adds a content state to an entity that the
	// proposer could read when it proposed this. See [End.Own].
	AddsFace bool `json:"adds_face,omitempty"`
	Erasure
	Relation *Relation `json:"relation,omitempty"`
	Warnings []Warning `json:"warnings,omitempty"`
	State    OpState   `json:"state"`
	// ClaimHash and ClaimUntil are set while State is applying. The hash is
	// [HashToken] of the claimant's token; the token itself is never stored.
	ClaimHash  string    `json:"claim_hash,omitempty"`
	ClaimUntil time.Time `json:"claim_until,omitzero"`
	DecidedBy  string    `json:"decided_by,omitempty"`
	Decided    time.Time `json:"decided,omitzero"`
	Review
}

// Review is what reviewers did to an op before applying it.
type Review struct {
	// EditedBy and Edited record a reviewer who changed the proposed side.
	EditedBy string    `json:"edited_by,omitempty"`
	Edited   time.Time `json:"edited,omitzero"`
	// Resolved are reviewers' choices about conflicts of a patch, see
	// [Store.ResolveOp]. They are not part of what the proposer sees.
	Resolved []Resolution `json:"resolved,omitempty"`
}

// Changeset is a proposer's set of ops, reviewed as one unit or op by op.
type Changeset struct {
	ID       string   `json:"id"`
	Proposer Proposer `json:"proposer"`
	// Source names what proposed it, for example a schedule or an MCP
	// client. It is a label, not an authentication boundary: every run that
	// shares an identity is one proposer to the ACL.
	Source  string    `json:"source"`
	Model   string    `json:"model,omitempty"`
	Note    string    `json:"note,omitempty"`
	Status  Status    `json:"status"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Expires time.Time `json:"expires"`
	Ops     []Op      `json:"ops"`
	// SeqFloor is the highest seq of an op that was removed from the changeset, so
	// a later append never reuses it.
	SeqFloor int `json:"seq_floor,omitempty"`
	// Revision goes up with every change of the changeset or its ops, so a
	// proposer notices a change by someone else, such as a rename. An erasure does
	// not raise it.
	Revision int64 `json:"revision"`
}

// SchedulePrefix starts the [Changeset.Source] of a scheduled task. The
// transport sets the source, never the client.
const SchedulePrefix = "schedule:"

// IsSchedule reports whether source is that of a scheduled task.
func IsSchedule(source string) bool { return strings.HasPrefix(source, SchedulePrefix) }

// Summary is a changeset without its ops, as [Store.List] returns it.
type Summary struct {
	ID       string
	Proposer Proposer
	Source   string
	Model    string
	Note     string
	Status   Status
	Created  time.Time
	Updated  time.Time
	Expires  time.Time
	// Counts holds the number of ops per state.
	Counts map[OpState]int
}

// Filter narrows [Store.List]. Zero fields do not narrow.
type Filter struct {
	// Proposer matches [Proposer.Identity], and Source [Changeset.Source].
	Proposer string
	Source   string
	Statuses []Status
	// Entity matches changesets with an undecided op (pending or applying)
	// whose target or relation endpoint is this entity id.
	Entity string
}

// Page asks for one page of [Store.List]. After is the cursor the previous
// page returned, empty for the first page. Limit is clamped to 1..[MaxPage].
type Page struct {
	After string
	Limit int
}

// Result is the outcome a reviewer's apply gives one claimed op.
type Result struct {
	Seq   int
	State OpState
}

// Claim is a reviewer's hold on some pending ops while they are applied.
// Token is chosen by the caller and must be unguessable; Until is when the
// claim lapses back to pending.
type Claim struct {
	Seqs  []int
	By    string
	Token string
	Until time.Time
}

// Usage counts the live changesets that the caps of [Store.Create] look at.
type Usage struct {
	// PerSource are the open and submitted ones of one identity and source.
	PerSource int
	// PerIdentity are the undecided ones of the identity, see [Status.Undecided].
	PerIdentity int
	// PerUser are the undecided ones of the user, less those of scheduled
	// tasks. It is 0 for the source of a scheduled task.
	PerUser int
	// Total are all in the store.
	Total int
}

// Upkeep is the part of a [Store] that keeps the changesets in step with the
// graph. A changeset copies entity content and ids, so it must follow what
// happens to the entities. The methods that return a number give that of the
// changesets they changed, and 0 when there was nothing left to do.
type Upkeep interface {
	// Prune removes expired changesets, skipping locked rows until a later pass.
	Prune(ctx context.Context, now time.Time) error
	// RenameEntity rewrites op targets and relation endpoints from from to
	// to, after a rename. It skips what the changeset itself creates, see
	// [End.Own]: that only shares the id. A pending create of to becomes stale when
	// it has no content state, because its row is taken then. With one, the row
	// can still be free, and the apply decides. Property values that hold entity
	// ids are not rewritten.
	RenameEntity(ctx context.Context, from, to string, now time.Time) error
	// MoveFaces moves the ops on each content state of entity id that moves
	// names to the state it maps to, after the stored rows moved. Each op moves
	// once, so moves may swap or chain states. It reaches what
	// [Upkeep.EraseEntity] would of a state, so a proposed state that is not
	// stored stays, and the apply decides on it. With the implicit face as a
	// source it leaves the relations: the source of one can be the entity itself.
	MoveFaces(ctx context.Context, id string, moves map[entity.Face]entity.Face, now time.Time) error
	// EraseEntity erases what the ops hold of the row ref, after a hard delete or a
	// purge of it. The implicit face means the whole entity, and another face only
	// the ops whose [End.Lookup] is that content state. It reaches every op that
	// names it, in any state and any changeset, and takes out the values, the body,
	// the warnings, the base version and the id. The shape of the op, its size, its
	// state and claim, and the status, expiry and revision of the changeset stay, so
	// that a proposer who lost sight of the entity does not see the erasure. An
	// erased op can be rejected, but not claimed or edited, and its erased id matches
	// nothing again.
	//
	// It leaves alone a create of a new entity that is not accepted, and what
	// builds on it, see [End.Own]. Those hold only what the proposer gave. That
	// includes a create planned on an entity that the proposer could not read.
	EraseEntity(ctx context.Context, ref entity.Ref, now time.Time) (int, error)
	// CountErasable returns how many changesets EraseEntity would change now.
	CountErasable(ctx context.Context, ref entity.Ref, now time.Time) (int, error)
	// EraseRelation erases the content of the ops on the relation key, as
	// EraseEntity does. The ids stay, because the entities can still exist.
	EraseRelation(ctx context.Context, key entity.RelationKey, now time.Time) (int, error)
	// StoredRefs returns one page of the rows that the ops of any stored changeset
	// name, also of an expired one: each [End.Lookup] once, in the order of
	// [entity.CompareRefs], without those that are [End.Own]. A page starts after after,
	// and a page shorter than limit is the last. A zero after gives the first.
	StoredRefs(ctx context.Context, after entity.Ref, limit int) ([]entity.Ref, error)
	// PurgeProposer removes every changeset of the user with userKey, see
	// [Proposer.UserKey], for an erasure of that person.
	PurgeProposer(ctx context.Context, userKey string) (int, error)
}

// Store is the backend contract for changesets.
//
// Implementations must be safe for concurrent use and apply each method
// atomically: a refused write changes nothing, and the caps hold under
// concurrency. Every time a method takes is normalized with [Instant], and
// every time it returns is in that form.
type Store interface {
	// Create stores cs with status open and no ops. It returns [ErrLimit]
	// past [MaxOpenPerSource], [MaxOpenPerIdentity] or [MaxOpenPerUser],
	// [ErrFull] past [MaxChangesets], [ErrConflict] when the id is taken, and
	// [ErrInvalid] per [CheckChangeset].
	Create(ctx context.Context, cs Changeset, now time.Time) (Changeset, error)
	// Usage counts what the caps of Create would count for p and source.
	// [Usage.Check] gives the error that Create would give.
	Usage(ctx context.Context, p Proposer, source string, now time.Time) (Usage, error)
	// Append adds ops to an open changeset of the same proposer identity and
	// source, numbering them after the existing ones. revision is the
	// [Changeset.Revision] that the caller planned against. All or none: it
	// returns [ErrNotFound] for another proposer or source, [ErrConflict] for
	// a changeset not open, [ErrChanged] when it has another revision,
	// [ErrIDTaken] for a generated id another proposal holds, and [ErrLimit]
	// past [MaxOps] or [MaxChangesetBytes].
	Append(
		ctx context.Context, id string, p Proposer, source string, revision int64, ops []Op, now time.Time,
	) (Changeset, error)
	// RemoveLast removes op seq from an open changeset of the same proposer
	// identity and source. It returns [ErrChanged] when the changeset has
	// another revision, or when seq is not its last op, because a later op may
	// build on it. The seq is not used again.
	// Other errors are those of Append.
	RemoveLast(
		ctx context.Context, id string, p Proposer, source string, revision int64, seq int, now time.Time,
	) (Changeset, error)
	// Discard removes an open changeset of the same proposer identity and
	// source with all its ops. One that was submitted is [ErrConflict]: it
	// can only be withdrawn.
	Discard(ctx context.Context, id string, p Proposer, source string, now time.Time) error
	// Get returns a live changeset, or [ErrNotFound].
	Get(ctx context.Context, id string, now time.Time) (Changeset, error)
	// List returns live changesets matching f, newest first by created time
	// then id, and the cursor of the next page, empty after the last.
	List(ctx context.Context, f Filter, pg Page, now time.Time) ([]Summary, string, error)
	// HighestReserved returns the highest number that a reserved id holds in
	// the series of prefix, as [entity.SequentialNumber] matches it, and 0
	// when there is none. It ignores a number above [MaxReservedNumber]. See
	// [ReservedIDs].
	HighestReserved(ctx context.Context, prefix string, now time.Time) (int, error)
	// Transition moves a changeset of the same proposer identity, whatever
	// its source, from one of from to to, when [CanTransition] allows it, and
	// sets its Expires. Another proposer is [ErrNotFound]. A status not in
	// from is [ErrConflict]; a withdrawal that expires past
	// [MaxUnreviewedLifetime] is [ErrInvalid].
	Transition(
		ctx context.Context, id string, p Proposer, from []Status, to Status, expires, now time.Time,
	) (Changeset, error)
	// ClaimOps moves the named pending ops of a submitted changeset to
	// applying under c; an op whose claim lapsed is taken over. All or none:
	// any other op, or a changeset not submitted, is [ErrConflict]. A claim
	// that outlasts the changeset extends its Expires, so the result of an
	// apply that is running can still be recorded.
	ClaimOps(ctx context.Context, id string, c Claim, now time.Time) (Changeset, error)
	// CompleteOps gives each op claimed under token its result state:
	// accepted, rejected or stale. Every claimed op needs a result. Once no
	// op is pending or applying, the changeset status is [DeriveStatus] and
	// its Expires becomes expires. The apply already happened, so a bad
	// expiry does not refuse the result: one past [MaxLifetime] is cut to
	// it, and one not after now leaves Expires as it is.
	CompleteOps(ctx context.Context, id, token string, rs []Result, expires, now time.Time) (Changeset, error)
	// ReleaseOps returns the ops claimed under token to pending.
	ReleaseOps(ctx context.Context, id, token string, now time.Time) error
	// RejectOps moves the named ops of a submitted changeset, each stored as
	// pending, to rejected, all or none, and derives the status as
	// CompleteOps does. An op under a claim is taken over first, except that an
	// erased op is rejected when its claim lapsed. An expiry that fails
	// [CheckExpires] is [ErrInvalid].
	RejectOps(ctx context.Context, id string, seqs []int, by string, expires, now time.Time) (Changeset, error)
	// EditOp replaces the proposed side of a pending op's values and body in
	// a submitted changeset, keeping each base, and records by as editor.
	// Values name properties the op already has; a nil body leaves the body
	// alone.
	EditOp(
		ctx context.Context, id string, seq int, vs []Value, body *string, by string, now time.Time,
	) (Changeset, error)
	// ResolveOp records a reviewer's [Resolution] on a pending patch of a
	// submitted changeset at revision, replacing one about the same conflict,
	// and sets its time. Another state, kind or status is [ErrConflict],
	// another revision [ErrChanged], and an invalid resolution [ErrInvalid].
	// An edit of a property or the body drops the resolutions about it, and
	// an erasure drops them all.
	ResolveOp(ctx context.Context, id string, seq int, revision int64, r Resolution, now time.Time) (Changeset, error)
	Upkeep
	// Close releases the backend's own resources. A shared handle, such as
	// the store's connection pool, stays open.
	Close() error
}

// Instant normalizes a time handed to a [Store]: UTC, truncated to the
// microsecond, without a monotonic reading, so every backend stores, compares
// and returns equal values.
func Instant(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

// Live reports whether cs is live at now.
func (cs Changeset) Live(now time.Time) bool { return Instant(now).Before(cs.Expires) }

// Summarize returns cs without its ops.
func (cs Changeset) Summarize(now time.Time) Summary {
	counts := map[OpState]int{}
	for _, op := range cs.Ops {
		counts[op.EffectiveState(now)]++
	}
	return Summary{
		ID: cs.ID, Proposer: cs.Proposer, Source: cs.Source, Model: cs.Model, Note: cs.Note,
		Status: cs.Status, Created: cs.Created, Updated: cs.Updated, Expires: cs.Expires, Counts: counts,
	}
}

// EffectiveState is the op's state at now: a lapsed claim reads as pending.
func (op Op) EffectiveState(now time.Time) OpState {
	if op.State == OpApplying && !Instant(now).Before(op.ClaimUntil) {
		return OpPending
	}
	return op.State
}

// References reports whether op targets entity id or has it as a relation
// endpoint.
func (op Op) References(id string) bool {
	if op.Target.ID == id {
		return true
	}
	return op.Relation != nil && (op.Relation.From.ID == id || op.Relation.To == id)
}

// Size is the number of bytes op counts against [MaxChangesetBytes]: every
// string and value it carries, or carried before it was erased.
func (op Op) Size() int {
	n := op.ErasedBytes + op.SizeShift + len(op.Type) + len(op.Target.ID) + len(op.Target.Face) +
		len(op.BaseVersion) + valuesSize(op.Values)
	if op.Body != nil {
		n += len(op.Body.Base) + len(op.Body.Proposed)
	}
	if r := op.Relation; r != nil {
		n += len(r.Type) + len(r.From.ID) + len(r.From.Face) + len(r.To) + valuesSize(r.Values)
	}
	for _, w := range op.Warnings {
		n += len(w.Code) + len(w.Path) + len(w.Detail)
	}
	return n
}

func valuesSize(vs []Value) int {
	n := 0
	for _, v := range vs {
		n += len(v.Property) + len(v.Base) + len(v.Proposed)
	}
	return n
}

// Size is the sum of [Op.Size] over ops.
func Size(ops []Op) int {
	n := 0
	for _, op := range ops {
		n += op.Size()
	}
	return n
}

// DeriveStatus returns the concluded status of a changeset none of whose ops
// is pending or applying at now, and false otherwise. Ops that all went stale
// give [StatusStale], since no reviewer decided them.
func DeriveStatus(ops []Op, now time.Time) (Status, bool) {
	accepted, stale := 0, 0
	for _, op := range ops {
		switch op.EffectiveState(now) {
		case OpPending, OpApplying:
			return "", false
		case OpAccepted:
			accepted++
		case OpStale:
			stale++
		case OpRejected:
		}
	}
	switch {
	case stale == len(ops):
		return StatusStale, true
	case accepted == len(ops):
		return StatusAccepted, true
	case accepted == 0:
		return StatusRejected, true
	default:
		return StatusPartial, true
	}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}
