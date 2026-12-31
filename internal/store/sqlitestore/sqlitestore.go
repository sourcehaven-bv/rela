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
// It is a composition: each embedded part holds one group of the
// [store.Store] methods and optional capabilities, and all of them run on the
// one [session] of this handle. A capability a caller finds by type assertion
// is promoted from its part or declared on Store; the checks below pin every
// one of them.
type Store struct {
	*session

	entityWriter
	relationWriter
	graphReader
	attachments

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
}

var (
	_ store.Store                  = (*Store)(nil)
	_ store.SequenceProvider       = (*Store)(nil)
	_ store.BulkMigrator           = (*Store)(nil)
	_ store.FamilyReplacer         = (*Store)(nil)
	_ store.GraphHeaderQueryer     = (*Store)(nil)
	_ store.GroupPager             = (*Store)(nil)
	_ store.HeaderPager            = (*Store)(nil)
	_ store.HeaderReader           = (*Store)(nil)
	_ store.InstantReader          = (*Store)(nil)
	_ store.MatchedCounter         = (*Store)(nil)
	_ store.MentionIndex           = (*Store)(nil)
	_ store.RetiredIDs             = (*Store)(nil)
	_ store.Rollupper              = (*Store)(nil)
	_ store.SoftDeleteProvider     = (*Store)(nil)
	_ store.TxRollback             = (*Store)(nil)
	_ store.VersionServiceProvider = (*Store)(nil)
)

// newStore assembles the parts of a store handle over one session.
func newStore(s *session) *Store {
	return &Store{
		session:        s,
		entityWriter:   newEntityWriter(s),
		relationWriter: relationWriter{relationReader{s}},
		graphReader:    graphReader{s},
		attachments:    attachments{s},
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

// graphReader answers graph queries, their counts, groups and roll-ups.
type graphReader struct{ *session }

// reads is the reader a graph query falls back to when the SQL builder cannot
// render it.
func (s graphReader) reads() naiveReader {
	return naiveReader{entityReader(s), relationReader(s), s}
}

// attachments stores attachment bytes next to the rows that own them.
type attachments struct{ *session }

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
	s := newStore(&session{db: db.DB(), writeMu: &sync.Mutex{}, hub: newHub()})
	for _, opt := range options {
		opt(s)
	}
	if err := reindexSearchText(ctx, s.session); err != nil {
		return nil, fmt.Errorf("sqlitestore: index search text: %w", err)
	}
	return s, nil
}

// --- execution seam -------------------------------------------------------

// session is what the parts of a [Store] run on: where statements go, and
// what happens after a write commits. The root store has one over the pool;
// each Tx makes one bound to the transaction's connection.
type session struct {
	db *sql.DB

	// writeMu serializes Tx bodies in-process, so a queued writer waits on a
	// mutex instead of burning its busy_timeout budget spinning on
	// SQLITE_BUSY. Only the root session takes it; a view never does.
	writeMu *sync.Mutex

	hub *hub

	// conn pins the transaction's connection on a view; nil on the root
	// session, where statements go to the pool.
	conn *sql.Conn

	// txPending buffers events raised inside a Tx until commit. Non-nil ALSO
	// marks "this session is inside a transaction" — the signal a nested Tx
	// uses to join rather than open a second one.
	txPending *pendingEvents
}

// inTransaction reports whether s is bound to an open transaction.
func (s *session) inTransaction() bool { return s.txPending != nil }

// afterCommit runs note once the write that raised it is durable: when the
// open transaction commits, or at once outside one. The strong Tx contract
// requires that neither an event nor an observer callback escapes for a
// transaction that later rolls back.
//
// It must never be called while holding a lock that a subscriber could
// contend on: the contract forbids emitting under a store lock.
func (s *session) afterCommit(note func(*hub)) {
	if s.inTransaction() {
		s.txPending.add(note)
		return
	}
	note(s.hub)
}

// emit announces ev to subscribers after the commit.
func (s *session) emit(ev store.Event) {
	s.afterCommit(func(h *hub) { h.publish(ev) })
}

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
func (s *session) q() querier {
	if s.conn != nil {
		return instantQuerier{inner: s.conn}
	}
	return instantQuerier{inner: s.db}
}

// write executes a mutating statement against the current target.
func (s *session) write(ctx context.Context, q string, args ...any) (sql.Result, error) {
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
	if s.inTransaction() {
		return nil
	}
	s.hub.closeSubscribers()
	return nil
}
