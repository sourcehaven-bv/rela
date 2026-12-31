// Package pgstore provides a PostgreSQL implementation of store.Store.
//
// # Connection ownership
//
// For the query path, pgstore does NOT own a connection or a DSN. New takes an
// injected [DBTX] handle — in production and in tests this is a *pgxpool.Pool.
// The wiring layer (internal/appbuild, behind //go:build postgres) builds the
// pool from the resolved DSN, runs [Migrate], and passes the pool here; it also
// owns closing the pool.
//
// A pool (not a single pgx.Tx) is required: the store opens its own
// transactions for multi-statement atomic operations (RenameEntity,
// cascade DeleteEntity) and must serve concurrent operations safely.
//
// # Change feed (cross-process)
//
// In addition to the injected query pool, a store opened via [Open] owns a
// change-feed listener (see feed.go / listener.go) holding its OWN dedicated
// connection, started in Open and stopped in Close. Each committed write emits
// a NOTIFY on the shared feed channel; the listener turns OTHER processes'
// notifications into store.Events on the same in-process Subscribe() fan-out as
// local writes, so multiple processes against one database see each other's
// changes. Store.Close stops the listener (closing its connection) before
// closing subscriber channels; it does not close the query pool.
//
// Event delivery is best-effort: a subscriber never sees an uncommitted write
// (emit and NOTIFY happen on/after commit), but it may MISS an event (full
// buffer, or a notification lost while disconnected). A seq-watermark catch-up
// recovers missed cross-process writes; consumers also re-snapshot. A store
// built with [New] (no listener wiring, e.g. the conformance harness) has only
// the in-process watcher.
//
// # Search
//
// The full-text search Backend lives in the same database (see search.go);
// the package doc on store.Store anticipates this ("smart backends ... provide
// native implementations sharing the same connection").
package pgstore

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
	"github.com/Sourcehaven-BV/rela/internal/userstate"
)

// DBTX is the subset of the pgx API pgstore needs. It is satisfied by
// *pgxpool.Pool, *pgx.Conn, and pgx.Tx. Production and tests inject a pool
// (see package doc for why a bare Tx is unsuitable).
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Store is a PostgreSQL-backed store.Store.
//
// It is a composition: each embedded part holds one group of the store.Store
// methods and optional capabilities, and all of them run on the one [session]
// of this handle. A capability a caller finds by type assertion is promoted
// from its part or declared on Store; the checks below pin them, and
// visiblesearch.go pins the search one.
//
// Content versioning (entity + relation history reads, version writes, purge)
// is NOT here: it lives in [VersionStore], a separate service injected by the
// composition root, because a store "just stores" and versioning is a distinct
// concern that merely shares the same database. Consumers reach it through the
// injected store.VersionService, never by asserting a capability on the store.
// [Store.UserState] has the same shape: a one-line factory handing the shared
// pool to [UserStateStore]. The reconciliation sweep is [VersionSweep], built
// and owned by the wiring site.
type Store struct {
	*session

	entityWriter
	relationWriter
	graphReader
	attachments
	derivedSchema
	advisoryLocks

	searchTitles SearchTitles

	// lifecycleMu guards the background work below and the closed flag. Open
	// sets the listener before the store is shared, so only later readers
	// take the lock.
	lifecycleMu sync.Mutex
	listener    *listener // nil unless a listener was started (see startListener)
	closed      bool
	// mentionReindex fills mention_targets for rows written without it (see
	// mentions.go). Nil unless Open started it.
	mentionReindex *mentionReindexer
	// searchTitleHeal recomputes search_title where it is out of date (see
	// searchtitle.go). Nil unless Open started it.
	searchTitleHeal *searchTitleHealer
}

var (
	_ store.Store                   = (*Store)(nil)
	_ store.SequenceProvider        = (*Store)(nil)
	_ store.BulkMigrator            = (*Store)(nil)
	_ store.DerivedSchemaReconciler = (*Store)(nil)
	_ store.FamilyReplacer          = (*Store)(nil)
	_ store.GraphHeaderQueryer      = (*Store)(nil)
	_ store.GroupPager              = (*Store)(nil)
	_ store.HeaderPager             = (*Store)(nil)
	_ store.HeaderReader            = (*Store)(nil)
	_ store.InstantReader           = (*Store)(nil)
	_ store.MatchedCounter          = (*Store)(nil)
	_ store.MentionIndex            = (*Store)(nil)
	_ store.PositionQueryer         = (*Store)(nil)
	_ store.RetiredIDs              = (*Store)(nil)
	_ store.Rollupper               = (*Store)(nil)
	_ store.SoftDeleteProvider      = (*Store)(nil)
	_ store.TxRollback              = (*Store)(nil)
	_ store.TypeWatermark           = (*Store)(nil)
	_ store.VersionServiceProvider  = (*Store)(nil)

	_ KeyedLocker = (*Store)(nil)

	_ interface {
		TryMigrationLock(ctx context.Context) (release func(), ok bool, err error)
		SetUniqueSpecProvider(specs []store.DerivedObjectSpec)
		UserState() (userstate.Store, error)
	} = (*Store)(nil)
)

// newStore assembles the parts of a store handle over one session.
func newStore(s *session) *Store {
	return &Store{
		session:        s,
		entityWriter:   newEntityWriter(s),
		relationWriter: relationWriter{relationReader{s}},
		graphReader:    graphReader{s},
		attachments:    attachments{s},
		derivedSchema:  derivedSchema{s},
		advisoryLocks:  advisoryLocks{session: s},
	}
}

// entityReader reads entity rows and the ids they hold or have retired.
type entityReader struct{ *session }

// entityWriter writes entity rows, one face or a whole family at a time.
type entityWriter struct{ entityReader }

func newEntityWriter(s *session) entityWriter { return entityWriter{entityReader{s}} }

// relationReader reads relation rows.
type relationReader struct{ *session }

// relationWriter writes relation rows.
type relationWriter struct{ relationReader }

// graphReader answers graph queries, their counts, groups, positions and
// roll-ups.
type graphReader struct{ *session }

// attachments stores attachment bytes, in the row or in object storage.
type attachments struct{ *session }

// derivedSchema converges the indexes the metamodel asks for and names the
// property behind a violation of one.
type derivedSchema struct{ *session }

// advisoryLocks hands out the session-scoped advisory locks of the store's
// pool and schema. Each held lock pins one pool connection.
type advisoryLocks struct {
	*session

	// keyedSlots caps concurrently held keyed locks; see keyedLockSlots.
	keyedSlots chan struct{}
}

// session is what the parts of a [Store] run on: where statements go, and
// what happens after a write commits. The root store has one over the pool;
// each Tx makes one bound to the transaction.
type session struct {
	db DBTX

	// Cross-process change feed (see feed.go / listener.go). Every process
	// LISTENs on one constant channel (feedChannel); these two fields are what
	// route a notification. originID identifies this store's own NOTIFY echoes
	// so the listener can skip them. schema is the schema this store's tables
	// live in, stamped into each payload so receivers on other schemas ignore
	// it — and doubling as the "feed is wired" flag: empty => the producer
	// no-ops, as for a New() store with no listener wiring.
	originID string
	schema   string

	hub         *hub
	uniqueSpecs *uniqueSpecs

	// txPending is nil outside a transaction. On the session a Tx callback
	// runs on (tx.go), it buffers in-process observer and subscriber
	// notifications so they are delivered on the parent's hub only after the
	// outer transaction commits — a subscriber must never observe a write that
	// later rolls back.
	txPending *txPending

	// blobs, when set by WithBlobStore, receives new attachment bytes. Nil
	// keeps them in the attachments table. See blob.go.
	blobs *blobBinding
}

// inTransaction reports whether s is bound to an open transaction.
func (s *session) inTransaction() bool { return s.txPending != nil }

// afterCommit runs note once the write that raised it is durable: when the
// open transaction commits, or at once outside one, so there the
// caller must have committed its write first.
func (s *session) afterCommit(note func(*hub)) {
	if s.inTransaction() {
		s.txPending.add(note)
		return
	}
	note(s.hub)
}

// emit announces ev to the in-process subscribers after the commit.
func (s *session) emit(ev store.Event) {
	s.afterCommit(func(h *hub) { h.fanOut(ev) })
}

// emitAll announces a batch of events in order (used by cascade delete and
// rename, which produce several events per operation).
func (s *session) emitAll(evs []store.Event) {
	s.afterCommit(func(h *hub) { h.fanOut(evs...) })
}

// hub delivers committed writes in this process: events to subscribers, and
// entity callbacks to observers.
type hub struct {
	observers []store.EntityObserver // notified synchronously after committed entity writes

	mu          sync.Mutex
	subscribers map[int]chan store.Event
	nextSubID   int
}

func newHub() *hub { return &hub{subscribers: make(map[int]chan store.Event)} }

// Option configures a Store.
type Option func(*Store)

// WithObserver registers an entity observer notified after committed entity
// writes. A nil observer is dropped silently, matching memstore.WithObserver
// and the app.FSFactory.AddObserver contract, so callers can pass the result
// of an optional search-backend factory without a nil guard.
// WithSearchTitles sets the type-to-title-property map free-text ranking
// uses; see [SearchTitles]. [Open] records it in the database; a store built
// with New alone ranks by whatever map was last recorded there.
func WithSearchTitles(t SearchTitles) Option {
	return func(s *Store) { s.searchTitles = t }
}

func WithObserver(o store.EntityObserver) Option {
	return func(s *Store) {
		if o == nil {
			return
		}
		s.hub.observers = append(s.hub.observers, o)
	}
}

// Delegate ID/property validation to the shared helpers so pgstore behaves
// identically to memstore/fsstore. (Relation matching is expressed directly in
// SQL — see relationWhere — rather than via storeutil.MatchRelation.)
var (
	validateID       = storeutil.ValidateID
	validateProperty = storeutil.ValidateProperty
)

// New constructs a Store over the injected handle. It does not run
// migrations — call [Migrate] first (the wiring layer does this once at
// startup; tests do it per schema). Returns an error if db is nil.
func New(db DBTX, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("pgstore: nil DBTX")
	}
	s := newStore(&session{
		db:          newInstantDB(db),
		originID:    newOriginID(),
		hub:         newHub(),
		uniqueSpecs: &uniqueSpecs{},
	})
	s.keyedSlots = keyedLockSlots(db)
	// The producer's schema is left empty here (producer no-ops) until a
	// listener is started via Open, which resolves it via resolveSchema. A
	// store built with New and no listener (e.g. the conformance harness)
	// simply emits no cross-process notifications — its in-process watcher is
	// unaffected.
	for _, opt := range opts {
		opt(s)
	}
	return s, nil
}

// --- Freshness ---

// LastModified returns the newest updated_at across entities and relations,
// or the zero time if both tables are empty.
func (s *Store) LastModified(ctx context.Context) (time.Time, error) {
	const q = `
		SELECT max(updated_at) FROM (
			SELECT updated_at FROM entities
			UNION ALL
			SELECT updated_at FROM relations
		) t`
	var t *time.Time
	if err := s.db.QueryRow(ctx, q).Scan(&t); err != nil {
		return time.Time{}, err
	}
	if t == nil {
		return time.Time{}, nil
	}
	return *t, nil
}

// --- Watcher ---

// Subscribe registers a buffered event channel. Events are delivered by
// non-blocking send (dropped when the buffer is full), matching the
// store.Watcher contract.
func (s *Store) Subscribe(bufSize int) (events <-chan store.Event, cancel func()) {
	return s.hub.subscribe(bufSize)
}

func (h *hub) subscribe(bufSize int) (events <-chan store.Event, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()

	ch := make(chan store.Event, bufSize)
	id := h.nextSubID
	h.nextSubID++
	h.subscribers[id] = ch

	cancel = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if _, ok := h.subscribers[id]; ok {
			delete(h.subscribers, id)
			close(ch)
		}
	}
	return ch, cancel
}

// fanOut delivers events in order to every subscriber via a non-blocking
// send. Delivery is intentionally LOSSY and UNORDERED across subscribers — a
// full subscriber buffer drops the event (matching the store.Watcher contract
// and memstore).
func (h *hub) fanOut(evs ...store.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ev := range evs {
		for _, ch := range h.subscribers {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// closeSubscribers closes and forgets every subscriber channel.
func (h *hub) closeSubscribers() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, ch := range h.subscribers {
		close(ch)
		delete(h.subscribers, id)
	}
}

func (h *hub) entityPut(e *entity.Entity) {
	for _, o := range h.observers {
		_ = o.EntityPut(e)
	}
}

func (h *hub) faceDeleted(id string, p entity.Face) {
	for _, o := range h.observers {
		if fo, ok := o.(store.FaceObserver); ok {
			_ = fo.EntityFaceDelete(id, p)
		}
	}
}

func (h *hub) lastFaceDeleted(id string) {
	for _, o := range h.observers {
		if _, ok := o.(store.FaceObserver); ok {
			continue
		}
		_ = o.EntityDelete(id)
	}
}

func (h *hub) entityRenamed(oldID string, renamed *entity.Entity) {
	for _, o := range h.observers {
		_ = o.EntityRenamed(oldID, renamed)
	}
}

// --- Lifecycle ---

// Close tears down the change-feed listener (if any) and the watcher: it stops
// the listener goroutine and closes its dedicated connection, then closes all
// subscriber channels. It does NOT close the injected pool — the wiring layer
// owns the pool's lifecycle — and it does not stop a [VersionSweep], which
// belongs to whoever built it.
//
// The listener is stopped FIRST (before subscriber channels close) so it can't
// emit onto a closing channel; it uses its own connection, not the pool, so
// closing it is independent of the pool's lifecycle.
//
// The background work is stopped outside lifecycleMu, because stop() blocks
// until its goroutine exits.
func (s *Store) Close() error {
	s.lifecycleMu.Lock()
	if s.closed {
		s.lifecycleMu.Unlock()
		return nil
	}
	s.closed = true
	l := s.listener
	s.listener = nil
	mr := s.mentionReindex
	s.mentionReindex = nil
	th := s.searchTitleHeal
	s.searchTitleHeal = nil
	s.lifecycleMu.Unlock()

	mr.stop() // nil-safe; blocks until the reindex goroutine exits
	th.stop() // likewise
	l.stop()  // nil-safe; blocks until the listener goroutine exits
	s.hub.closeSubscribers()
	return nil
}
