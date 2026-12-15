package comments

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/principal"
	"github.com/Sourcehaven-BV/rela/internal/wakeup"
)

// idBytes is the entropy in a minted comment ID. 10 bytes -> 16 base32
// characters, which is far more than a per-target thread needs; comment IDs
// are opaque handles, never typed by a human, so there is no reason to trade
// collision headroom for brevity the way entity IDs do.
const idBytes = 10

// idEncoding is unpadded lowercase base32 — case-insensitive and free of the
// characters that would complicate a URL path segment.
var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// Clock supplies the current time. Injected rather than read from the wall
// clock so tests can pin CreatedAt and assert List's ordering deterministically
// — the same treatment userstate gives expiry, and for the same reason.
//
// Nil: never; [NewService] substitutes time.Now.
type Clock func() time.Time

// Service is the write path for comments: it stamps identity, mints IDs,
// validates input, and delegates persistence to a [Store].
//
// It is the only thing that constructs a [Comment], which is what makes the
// server-written fields trustworthy — there is no path where a client-supplied
// ID or Author reaches storage.
type Service struct {
	store Store
	now   Clock
	// added is told about every comment Add stored.
	//
	// Nil: accepted; nobody is told.
	added AddedHook
	// changed is woken with an entity's [Topic] after a write to its
	// comments succeeds; see [Service.Subscribe].
	changed wakeup.Hub
}

// Topic is the wake topic of the comments on the entity family id.
func Topic(id string) string { return "m:" + id }

// Subscribe returns a subscription that receives [Topic] of an entity
// after a write to its comments through this Service succeeds. Writes by
// another process are not seen.
func (s *Service) Subscribe() *wakeup.Sub { return s.changed.Subscribe() }

// wakeOnSuccess wakes the topics of ids when the write succeeded (err nil).
func (s *Service) wakeOnSuccess(err error, ids ...string) {
	if err != nil {
		return
	}
	for _, id := range ids {
		s.changed.Wake(Topic(id))
	}
}

// AddedHook is told after [Service.Add] stored a comment. It gets the
// target only, never the comment: what it does with the event must not
// depend on the body. It runs on the caller's ctx, after the write, and
// cannot fail the add.
type AddedHook interface {
	CommentAdded(ctx context.Context, target Target)
}

// Option configures a [Service] built by [NewService].
type Option func(*Service)

// WithAddedHook tells h about every comment the Service adds.
//
// Nil: accepted; nobody is told.
func WithAddedHook(h AddedHook) Option {
	return func(s *Service) { s.added = h }
}

// NewService returns a Service over st.
//
// Nil: st is required and rejected when nil — a Service with no store would
// silently discard every comment, and the failure would surface far from its
// cause. clock may be nil, in which case time.Now is used.
func NewService(st Store, clock Clock, opts ...Option) (*Service, error) {
	if st == nil {
		return nil, errors.New("comments: NewService requires a Store")
	}
	if clock == nil {
		clock = time.Now
	}
	s := &Service{store: st, now: clock}
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// AddRequest is the caller-supplied part of a new comment.
//
// Note what is absent: ID, Author and CreatedAt. They are not fields a caller
// may set, so they are not fields this struct carries — the wire type cannot
// express the forgery, rather than expressing it and having it stripped later.
type AddRequest struct {
	Anchor Anchor
	Body   string
}

// Add stores a new comment on target, attributed to the ctx principal.
//
// The author is taken from ctx and never from the request. An unstamped
// principal is refused ([ErrUnknownAuthor]) rather than recorded as "unknown":
// a comment nobody is recorded as having written can never satisfy an
// *-own permission check, so storing one creates a record its author can
// neither edit nor delete.
func (s *Service) Add(ctx context.Context, target Target, req AddRequest) (_ Comment, err error) {
	defer func() { s.wakeOnSuccess(err, target.ID) }()
	author, err := authorFrom(ctx)
	if err != nil {
		return Comment{}, err
	}
	if vErr := req.Anchor.Validate(); vErr != nil {
		return Comment{}, vErr
	}
	if vErr := ValidateBody(req.Body); vErr != nil {
		return Comment{}, vErr
	}

	existing, err := s.store.List(ctx, target)
	if err != nil {
		return Comment{}, err
	}
	if len(existing) >= MaxPerTarget {
		return Comment{}, fmt.Errorf("%w: %d is the limit", ErrTooManyComments, MaxPerTarget)
	}

	id, err := mintID()
	if err != nil {
		return Comment{}, err
	}
	c := Comment{
		ID:        id,
		Author:    author,
		CreatedAt: s.now().UTC(),
		Anchor:    req.Anchor,
		Body:      req.Body,
	}
	if err := s.store.Add(ctx, target, c); err != nil {
		return Comment{}, err
	}
	if s.added != nil {
		s.added.CommentAdded(ctx, target)
	}
	return c, nil
}

// List returns the target's comments, oldest first.
//
// The ACL gate is the caller's job: this returns everything stored for the
// target. Callers on a served path must have resolved the target's read
// verdict and the comment:read permission first.
func (s *Service) List(ctx context.Context, target Target) ([]Comment, error) {
	return s.store.List(ctx, target)
}

// Count returns the thread size of each target, keyed by [Target.Key]; see
// [Store.Count]. The ACL gate is the caller's job, as with List.
func (s *Service) Count(ctx context.Context, targets []Target) (map[string]int, error) {
	return s.store.Count(ctx, targets)
}

// Get returns one comment by ID, or [ErrNotFound].
//
// It exists chiefly so a handler can resolve a comment's author *before*
// deciding whether an *-own permission covers the requested mutation.
//
// The ACL gate is the caller's job, as with List.
func (s *Service) Get(ctx context.Context, target Target, id string) (Comment, error) {
	return s.store.Get(ctx, target, id)
}

// Update replaces a comment's body and resolved flag.
//
// Author, CreatedAt and Anchor are not editable: an edit must not be able to
// change who said something or what it was said about. Authorization —
// including whether the ctx principal owns this comment — is the caller's job.
func (s *Service) Update(ctx context.Context, target Target, id, body string, resolved bool) (err error) {
	defer func() { s.wakeOnSuccess(err, target.ID) }()
	if err := ValidateBody(body); err != nil {
		return err
	}
	return s.store.Update(ctx, target, id, body, resolved)
}

// SetResolved flips a comment's resolved flag only if it differs, reporting
// whether this call changed it. See [Store.SetResolved]. Authorization is the
// caller's job.
func (s *Service) SetResolved(ctx context.Context, target Target, id string, resolved bool) (_ bool, err error) {
	defer func() { s.wakeOnSuccess(err, target.ID) }()
	return s.store.SetResolved(ctx, target, id, resolved)
}

// Delete removes one comment. Authorization is the caller's job.
func (s *Service) Delete(ctx context.Context, target Target, id string) (err error) {
	defer func() { s.wakeOnSuccess(err, target.ID) }()
	return s.store.Delete(ctx, target, id)
}

// EntityRenamed re-keys the renamed entity's comments.
//
// This implements entitymanager's AliasRewriter hook rather than
// [store.EntityObserver], for the reason that hook documents: every store fires
// the observer as `_ = o.EntityRenamed(...)`, discarding the error. That is the
// right trade for a search index, which can be rebuilt from the store. It is
// the wrong trade here — comments exist ONLY in the comment store, so a
// swallowed re-key failure leaves a thread filed under an id nothing resolves
// to, still on disk and completely unreachable, with no signal anywhere.
//
// Load-bearing either way: rename emits exactly one notification, never a
// delete followed by a create, so a service that ignored it would strand every
// comment on every renamed entity.
func (s *Service) EntityRenamed(ctx context.Context, oldID, newID string) (err error) {
	defer func() { s.wakeOnSuccess(err, oldID, newID) }()
	if oldID == newID {
		return nil
	}
	return s.store.Rename(ctx, oldID, newID)
}

// EntityDeleted drops the deleted entity's comments.
//
// Unlike the CalDAV alias service — which deliberately KEEPS its references so
// a stale client write can be refused — comments are dropped: rela permits id
// reuse, so a later entity taking this id would otherwise inherit the previous
// occupant's thread and present someone else's remarks as its own.
func (s *Service) EntityDeleted(ctx context.Context, entityID string) (err error) {
	defer func() { s.wakeOnSuccess(err, entityID) }()
	// All faces: the entity is gone, so a thread left on any face would be
	// stranded at an id nothing can reach.
	return s.store.DeleteAllFaces(ctx, entityID)
}

// EntityFaceDeleted drops the thread of one deleted face, leaving the entity's
// other faces untouched.
//
// Dropped for the reason EntityDeleted gives: a face of the same name created
// later would otherwise inherit remarks about content that no longer exists.
func (s *Service) EntityFaceDeleted(ctx context.Context, entityID string, face entity.Face) (err error) {
	defer func() { s.wakeOnSuccess(err, entityID) }()
	return s.store.DeleteTarget(ctx, Target{ID: entityID, Face: face})
}

// FaceMoved moves a thread from one face of an entity to another, for a row
// that a data migration relocated rather than deleted (BUG-6OZBP9).
//
// Moved, not dropped: the content is the same, it only sits at a new
// coordinate. migrate_face and adopt-face move rows off the zero coordinate,
// which is where every comment written before the type declared faces is
// stored, so dropping here would erase commentary because of a schema change.
//
// Built from List, Add and Delete rather than a new [Store] method, so every
// backend already honors it. Add persists a comment as given, so author,
// timestamps, anchor and resolved flag all survive the move.
//
// Idempotent, which is what lets a re-run of a failed migration converge: a
// comment already at the destination is skipped, and each source comment is
// deleted only after it has arrived. On an id collision the destination's
// comment wins, for the reason [MergeThreads] gives. Only the comments this
// call listed are deleted, so a comment posted at the source meanwhile stays
// there for the next call to move rather than being lost.
//
// [MaxPerTarget] is not enforced: merging into an occupied destination may
// exceed it. The cap limits what a client can post; refusing here would
// strand comments mid-migration instead, which is worse than a long thread.
func (s *Service) FaceMoved(ctx context.Context, entityType, entityID string, from, to entity.Face) error {
	return s.FacesMoved(ctx, entityType, entityID, map[entity.Face]entity.Face{from: to})
}

// FacesMoved is [Service.FaceMoved] for every face in moves at once, as a
// conversion maps them. Each comment moves once, so moves may swap or chain
// faces: all threads are read first, every comment is added at its
// destination, and only then are the listed comments deleted at their source.
func (s *Service) FacesMoved(
	ctx context.Context, entityType, entityID string, moves map[entity.Face]entity.Face,
) (err error) {
	defer func() { s.wakeOnSuccess(err, entityID) }()
	moves = maps.Clone(moves)
	maps.DeleteFunc(moves, func(from, to entity.Face) bool { return from == to })
	m := faceMoves{s: s, entityType: entityType, entityID: entityID, moves: moves}
	listed, err := m.list(ctx)
	if err != nil {
		return err
	}
	arrived, err := m.add(ctx, listed)
	if err != nil {
		return err
	}
	return m.remove(ctx, listed, arrived)
}

// faceMoves is one call of [Service.FacesMoved]; no move maps a face to itself.
type faceMoves struct {
	s                    *Service
	entityType, entityID string
	moves                map[entity.Face]entity.Face
}

// placed is a comment id at a face.
type placed struct {
	face entity.Face
	id   string
}

func (m faceMoves) target(face entity.Face) Target {
	return Target{Type: m.entityType, ID: m.entityID, Face: face}
}

// list reads the thread of every face that a move names.
func (m faceMoves) list(ctx context.Context) (map[entity.Face][]Comment, error) {
	listed := map[entity.Face][]Comment{}
	for from, to := range m.moves {
		for _, face := range []entity.Face{from, to} {
			if _, ok := listed[face]; ok {
				continue
			}
			thread, err := m.s.store.List(ctx, m.target(face))
			if err != nil {
				return nil, err
			}
			listed[face] = thread
		}
	}
	return listed, nil
}

// add puts each listed comment at its destination, unless one with its id is
// there, and returns where comments arrived.
func (m faceMoves) add(ctx context.Context, listed map[entity.Face][]Comment) (map[placed]bool, error) {
	arrived := map[placed]bool{}
	for from, to := range m.moves {
		for _, c := range listed[from] {
			if slices.ContainsFunc(listed[to], func(o Comment) bool { return o.ID == c.ID }) {
				continue
			}
			if err := m.s.store.Add(ctx, m.target(to), c); err != nil {
				return nil, err
			}
			arrived[placed{to, c.ID}] = true
		}
	}
	return arrived, nil
}

// remove deletes each listed comment at its source, except one that another
// move just put there.
func (m faceMoves) remove(ctx context.Context, listed map[entity.Face][]Comment, arrived map[placed]bool) error {
	for from := range m.moves {
		for _, c := range listed[from] {
			if arrived[placed{from, c.ID}] {
				continue
			}
			if err := m.s.store.Delete(ctx, m.target(from), c.ID); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
	}
	return nil
}

// authorFrom resolves the comment author from ctx.
//
// Uses [principal.Stamped] rather than From because the two cases differ here:
// From's unknown/unknown default is a reasonable audit-log placeholder but an
// unusable comment author (see [Service.Add]).
func authorFrom(ctx context.Context) (string, error) {
	p, ok := principal.Stamped(ctx)
	if !ok {
		return "", ErrUnknownAuthor
	}
	user := strings.TrimSpace(p.User)
	if err := ValidAuthor(user); err != nil {
		return "", err
	}
	return user, nil
}

// ValidAuthor reports whether user may author a comment. A person may. Of
// the job identities only an `integration:` one may (TKT-RQKKS9): an outside
// actor, such as a coding agent, whose remarks belong in the thread the way
// a person's do. Request paths refuse the namespace, so today only stdio
// `rela mcp --run-as` stamps one, and there the name is a self-asserted
// label, not an authenticated identity. A `system:` identity is refused,
// rela's own or an operator's: a system job has no business authoring
// commentary in a human's thread. Empty and
// [principal.Unknown] are refused because nobody could edit or delete what
// they wrote.
func ValidAuthor(user string) error {
	if user == "" || user == principal.Unknown {
		return ErrUnknownAuthor
	}
	if !principal.IsReserved(user) {
		return nil
	}
	if strings.HasPrefix(user, principal.IntegrationPrefix) && principal.ValidJobIdentity(user) == nil {
		return nil
	}
	if strings.HasPrefix(user, principal.IntegrationPrefix) {
		return fmt.Errorf("%w: %q is not a valid integration identity", ErrUnknownAuthor, user)
	}
	return fmt.Errorf("%w: %q is a reserved system identity", ErrUnknownAuthor, user)
}

// mintID returns a fresh opaque comment ID.
func mintID() (string, error) {
	buf := make([]byte, idBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("comments: generating id: %w", err)
	}
	return idEncoding.EncodeToString(buf), nil
}

// SortComments orders comments oldest-first with the ID as a tie-break.
//
// Shared by every backend so ordering is defined in ONE place: a thread must
// render identically regardless of which backend served it, and two
// implementations sorting "the same way" independently is how that guarantee
// quietly stops holding. The ID tie-break matters because a clock with
// coarse resolution can stamp two comments in one tick.
func SortComments(list []Comment) {
	slices.SortStableFunc(list, func(a, b Comment) int {
		return cmp.Or(
			a.CreatedAt.Compare(b.CreatedAt),
			cmp.Compare(a.ID, b.ID),
		)
	})
}

// MergeThreads appends arriving to occupying, dropping any arrival whose ID the
// destination already uses, and returns the result sorted.
//
// This is what a Rename into an OCCUPIED destination must do, and it is here
// for the same reason [SortComments] is: every backend owes the same answer,
// and two implementations agreeing independently is how that quietly stops
// being true. The database backends get it from ON CONFLICT DO NOTHING; the
// in-memory and file backends call this.
//
// The destination's own comment wins on a collision — it is the one a reader
// may already have seen. Dropping the arrival rather than keeping both matters
// because the service addresses a comment by (target, id): a thread holding one
// ID twice makes the second copy unreachable, and an Update or Delete aimed at
// it silently hits the first instead. Collisions need a restored backup or a
// re-import to arise at all (IDs carry 80 bits of crypto/rand), but the damage
// they do is lasting rather than transient.
func MergeThreads(occupying, arriving []Comment) []Comment {
	if len(occupying) == 0 {
		SortComments(arriving)
		return arriving
	}
	taken := make(map[string]struct{}, len(occupying))
	for _, c := range occupying {
		taken[c.ID] = struct{}{}
	}
	// Fresh array rather than appending in place: occupying may alias a slice
	// the caller still holds (a map value, a read buffer).
	merged := make([]Comment, 0, len(occupying)+len(arriving))
	merged = append(merged, occupying...)
	for _, c := range arriving {
		if _, dup := taken[c.ID]; !dup {
			merged = append(merged, c)
		}
	}
	SortComments(merged)
	return merged
}
