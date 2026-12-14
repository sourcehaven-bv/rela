// Package sqlitestore implements [store.Store] on an embedded SQLite database.
//
// It BORROWS a handle opened by [sqlitedb], which owns the file: the pool, the
// single-writer lock and the schema ladder are all that package's. A rela
// database holds the entity graph AND the operator's config, so neither owns
// the other; this package's job is the graph.
//
// It targets the SINGLE-PROCESS deployment — the desktop app and a single
// rela-server — and sits between fsstore and pgstore: it gives up fsstore's
// git-diffable markdown files and pgstore's cross-process serialization, and in
// return provides indexed queries without a database server and real
// transaction rollback (DEC-LFSYNY).
//
// # Single writer, enforced
//
// Single-process is not an assumption this package hopes holds; sqlitedb.Open takes an
// exclusive lock on a sidecar file and refuses to start when another process
// holds it. That matters because rela's `unique:` enforcement is an
// untransacted scan in entitymanager: with two processes writing the same
// database there is no backstop, and the failure is silent.
//
// # Findings carried from the spike (TKT-TWIO11) — do not rediscover
//
// Each of these was measured, and each is cheap to reintroduce by accident:
//
//   - PRAGMAs go in the DSN, never db.Exec. A PRAGMA is per-connection, so
//     db.Exec configures whichever pooled connection served it and leaves every
//     later one at the default — while reading back correctly. Measured:
//     busy_timeout set that way failed at 0.00s instead of waiting 5s.
//   - Transactions use BEGIN IMMEDIATE. A deferred transaction that reads then
//     writes must upgrade its lock mid-flight, and the upgrade cannot wait, so
//     it returns SQLITE_BUSY regardless of busy_timeout.
//   - Never serialize by shrinking the pool. MaxOpenConns(1) deadlocks: Tx
//     pins the only connection while readers block waiting for one. That is
//     database/sql pool starvation, not a SQLite lock.
package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/sqlitedb"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// parseTime reads a timestamp column written by sqlitedb.FormatTime. It parses
// as RFC3339Nano because Go's fixed-width layout rejects fewer than nine
// fractional digits, while RFC3339Nano accepts any count, nine included.
//
// The timezone is load-bearing: a naive timestamp parses back to a time that
// compares wrong against every consumer's clock, and store.Freshness is
// consumed by index-rebuild logic that does exactly that comparison.
func parseTime(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

// Store is a SQLite-backed [store.Store].
//
// Nil: never returned nil by sqlitedb.Open; a nil *Store is a programming error, not a
// supported "no store" value.
//
// The method count is the MANDATED store.Store interface, not accreted sprawl:
// all but one of the exported methods are the interface itself, and the
// remaining one is the constructor-adjacent JournalMode accessor. It ratchets
// with the interface, exactly as memstore's and
// fsstore's directives do — a "required interface" exception rather than a
// target to reduce. Anything ADDED beyond the interface should raise the
// question this line exists to ask.
//
// Two bumps since the first draft, both from review and both unexported
// helpers rather than new API: wrapping DeleteEntity in a transaction split it
// into an exported method plus a locked helper (the shape RenameEntity already
// had), and the schema guard carried the user_version check. The EXPORTED
// count has not moved, which is the number that actually measures coupling.
//
// The count came back DOWN when the connection was split out (TKT-S1EVV7):
// opening, PRAGMA verification and the migration ladder are Conn's, not the
// store's. Ratcheting the directive down with it is the point — see
// TKT-N0IKN9.
//
// Then back up by one for ProjectFiles, which is the exception the numbers
// exist to make you argue for rather than take silently. It is a one-line
// accessor over the pool the store already holds, and it has to be ON the
// store: the wiring site discovers the store-backed config layer by type
// assertion, so an accessor reachable only from Conn would make that assertion
// fail with no error anywhere. Still a net -2 against the pre-split count.
//
// The content-states surface (TKT-DOFYR1 / TKT-C1XUA8 / TKT-WAV8XP) is the
// latest interface growth: the per-face read, DeleteFace and
// DeleteRelationState are store.Store methods, and each brought its own locked
// helper plus the family/relation scan helpers the family-wide semantics need.
// Interface-driven again, so the numbers move with store.Store rather than
// with this type.
//
// Content versioning adds exactly ONE exported method here: VersionStore(),
// the OPTIONAL capability store.VersionServiceProvider declares, which the
// wiring site discovers by type assertion, so it has to be on the store. The
// reconciliation sweep is a separate service, [VersionSweep], built and owned
// by the wiring site; the store holds no state for it (TKT-IPXEZQ, -1
// exported / -1 method when the old StartVersionSweep left). Everything else the feature needs hangs off *VersionStore instead: the seven
// service methods, the lineage walks, the purge guardrails, and the
// RelationRecordID accessor that pgstore also keeps off its Store for this
// exact reason. The synchronous tick sweepNow is a free function taking the
// store rather than a method, since nothing about it needs to be one.
//
// +1 exported / +2 methods (TKT-34XS2R): UpdateEntityIf joined the mandated
// store.Store interface, and the conditional core it shares with the
// unconditional path is the second. Required-interface exception again — the
// CAS precondition has to be evaluated atomically with the write, so it
// cannot live anywhere but on the type that owns the write.
//
// +3 exported / +5 methods (TKT-U9DYW4): ListEntityHeaders, GraphQueryHeaders
// and CountMatched are optional store capabilities (store.HeaderReader,
// GraphHeaderQueryer, MatchedCounter), each consumed through its one-method
// interface; they sit here because they share the type's SQL builders and
// transaction-aware handle. The other two are their shared row helpers.
//
// +1 exported / +2 methods (TKT-HH7PKJ): SwapRelationEndpoints is an OPTIONAL
// store capability (store.BulkMigrator), reached by type-asserting the store
// handle, so it must live on this type for the assertion to find it. The
// second method is its private pre-read helper, which exists because the
// events name triples that no longer exist once the UPDATE has run.
//
// +3 exported / +3 methods (TKT-B51CYD): GraphQueryHeaders, CountMatched and
// ListEntityHeaders are the OPTIONAL capabilities store.GraphHeaderQueryer,
// store.MatchedCounter and store.HeaderReader, found by type assertion, so
// they must live on this type. The SQL they run is built by free functions in
// graphsql.go.
//
// -2 exported (TKT-KQXVF7): UpdateRelationState and
// DeleteRelationState folded into UpdateRelation and DeleteRelation, which
// now take an entity.RelationKey that carries the tail.
// +1 exported / +1 method: SoftDelete, the optional store.SoftDeleteProvider
// accessor. The work lives on softDeleter and free functions in softdelete.go.
//
// +1 exported / +1 method (TKT-Q6AKUN): MentionSources, the optional
// store.MentionIndex capability. Its helpers are free functions in mentions.go.
//
// +1 exported (entity conversion): ReplaceEntityFamily is required by
// store.FamilyReplacer so a type change can replace all rows of one entity
// family under the same store transaction.
//
// +1 exported / +1 method (TKT-6I2OPG): Rollup, the optional store.Rollupper
// capability. Its SQL builder is free functions in rollup.go.
//
// +1 exported / +1 method (TKT-J6GISC3): Successors, the optional
// store.RetiredIDs capability. Its helpers are free functions in retired.go.
//
// +1 exported / +1 method: TxRollsBack, the optional store.TxRollback
// capability (TKT-ZMPDZ3R).
//
// +1 exported / +1 method (TKT-GIAGLQ3): IDTakenFolded, required by
// store.FoldedIDReader in store.Store.
// +1 exported / +1 method (TKT-K5NDTA8): StoredSpellings, required by the same.
// +1 exported / +1 method (TKT-Q918DFR): ListEntityHeadersPage, the optional
// store.HeaderPager capability. It shares the free function queryEntityPage
// with ListEntitiesPage.
//
// +1 exported / +1 method (TKT-DHT6IZS): GraphGroupHeaders, the optional
// store.GroupPager capability.
//
//plimsoll:max-methods=64
//plimsoll:max-exported-methods=46
type Store struct {
	db *sql.DB

	// observers receive derived-state callbacks. Fixed at construction — see
	// WithObserver.
	observers []store.EntityObserver

	// writeMu serializes Tx bodies in-process, so a queued writer waits on a
	// mutex instead of burning its busy_timeout budget spinning on
	// SQLITE_BUSY. Only the root store takes it; a view never does.
	writeMu sync.Mutex

	// versionMu makes a version purge mutually exclusive with a reconciliation
	// sweep tick. It is the in-process stand-in for pgstore's
	// pg_try_advisory_lock, and it is sufficient for the same reason the rest
	// of this backend is single-writer: sqlitedb.Open holds an exclusive
	// sidecar lock and refuses a second process, so the only writers that can
	// race are goroutines here.
	//
	// Separate from writeMu deliberately. writeMu serializes Tx bodies, which
	// a sweep tick does not take, and a sweep can run for a while — folding
	// the two would make every ordinary write queue behind a tick for no
	// correctness gain.
	versionMu sync.Mutex

	subMu sync.Mutex
	subs  map[int]chan store.Event
	next  int

	// conn pins the transaction's connection on a view; nil on the root store,
	// where statements go to the pool.
	conn *sql.Conn

	// txPending buffers events raised inside a Tx until commit. Non-nil ALSO
	// marks "this view is inside a transaction" — the signal a nested Tx uses
	// to join rather than open a second one.
	txPending *pendingEvents

	// parent is the root store a view publishes through, so subscribers
	// registered on the root observe events emitted inside a Tx.
	parent *Store
}

// pendingEvents buffers post-commit work raised inside a transaction.
//
// It holds CALLBACKS rather than events because observers must be deferred
// too, not just the event fan-out: an observer that fires inside a rolled-back
// transaction leaves the search index holding a phantom entity, and nothing
// self-heals until a full reindex. One buffer keeps events and observer
// callbacks in the order they were raised.
type pendingEvents struct {
	mu    sync.Mutex
	notes []func(*Store)
}

// New builds a store on an already-opened database.
//
// It BORROWS the handle rather than owning it: the file — the pool, the
// single-writer lock, the schema — belongs to [sqlitedb.DB], and closing the
// store does not close the database. That inversion is deliberate. A rela
// database holds two unrelated things, the entity graph and the operator's
// config, and neither should own the other or the file they share; the caller
// opens once and hands the same handle to both.
//
// It also mirrors pgstore, whose New likewise takes an injected pool that the
// wiring site owns and closes.
//
// ctx bounds the search-text backfill New runs for rows written before the
// v22 rung; see reindexSearchText.
//
// Nil: rejected — a nil database is a wiring mistake, and failing here beats a
// panic on the first query.
func New(ctx context.Context, db *sqlitedb.DB, options ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("sqlitestore: nil database")
	}
	s := &Store{
		db:   db.DB(),
		subs: map[int]chan store.Event{},
	}
	for _, opt := range options {
		opt(s)
	}
	if err := reindexSearchText(ctx, s); err != nil {
		return nil, fmt.Errorf("sqlitestore: index search text: %w", err)
	}
	return s, nil
}

// --- execution seam -------------------------------------------------------

type querier interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// q returns the execution target: the pinned transaction connection inside a
// Tx, the pool otherwise. One seam means one set of method bodies serves both.
//
// Both pass through [instantQuerier], which answers reads under a read
// instant from the version history and refuses writes.
func (s *Store) q() querier {
	if s.conn != nil {
		return instantQuerier{inner: s.conn}
	}
	return instantQuerier{inner: s.db}
}

// write executes a mutating statement against the current target.
func (s *Store) write(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return s.q().ExecContext(ctx, q, args...)
}

// --- Lifecycle ------------------------------------------------------------

// Close releases this store's subscribers.
//
// It does NOT close the database: the store borrows a handle owned by
// [sqlitedb.DB], and the wiring site that opened the file closes it. Nor does
// it stop a [VersionSweep]: the sweep belongs to whoever built it. A
// transaction view closes nothing at all.
func (s *Store) Close() error {
	if s.parent != nil {
		return nil
	}
	s.subMu.Lock()
	for id, ch := range s.subs {
		delete(s.subs, id)
		close(ch)
	}
	s.subMu.Unlock()

	return nil
}
