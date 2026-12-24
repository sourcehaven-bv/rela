package pgstore

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Sourcehaven-BV/rela/internal/search"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/elementnaive"
)

// SetCatchUpIntervalForTest shortens the listener's safety-net catch-up poll so
// tests don't wait the production 30s, restoring it on cleanup. A non-positive
// d disables the poll entirely (the listener blocks on the live notification
// alone) — used to isolate the live feed. Test-only. catchUpInterval is an
// atomic, so this is safe vs the listener goroutines that read it concurrently.
func SetCatchUpIntervalForTest(t *testing.T, d time.Duration) {
	t.Helper()
	prev := catchUpInterval.Load()
	catchUpInterval.Store(int64(d))
	t.Cleanup(func() { catchUpInterval.Store(prev) })
}

// SetNotifyDisabledForTest suppresses the producer's pg_notify for the test's
// duration (restored on cleanup), so an ordinary write commits without a live
// notification and the seq-watermark catch-up is the only delivery channel.
// Test-only. notifyDisabled is an atomic; the listener tests that use it run
// sequentially (no t.Parallel).
func SetNotifyDisabledForTest(t *testing.T, disabled bool) {
	t.Helper()
	prev := notifyDisabled.Swap(disabled)
	t.Cleanup(func() { notifyDisabled.Store(prev) })
}

// FeedPayloadForTest builds a NOTIFY payload for an entity event with the given
// origin, schema and id, exactly as the producer would. Test-only.
func FeedPayloadForTest(origin, schema string, op store.EventOp, id string) string {
	return notifyPayload(origin, schema, store.Event{Op: op, EntityID: id})
}

// NotificationEmitsForTest runs the listener's handleNotification with a
// listener bound to (selfOrigin, selfSchema) and the given payload, and reports
// whether an event was emitted to a subscriber. This isolates the filter
// decisions from feed/DB timing. Test-only.
//
// selfSchema is an explicit parameter rather than defaulted: with a shared
// channel, "" == "" would make a caller that forgot it pass vacuously, which is
// the exact failure mode the schema filter exists to prevent.
func NotificationEmitsForTest(t *testing.T, selfOrigin, selfSchema, payload string) bool {
	t.Helper()
	s := newStore(&session{hub: newHub()})
	ch, cancel := s.Subscribe(1)
	defer cancel()

	l := &listener{store: s.session, originID: selfOrigin, schema: selfSchema}
	l.handleNotification(&pgconn.Notification{Payload: payload})

	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// WriteAdvisoryLockKeyForTest exposes the Tx write-serialization advisory
// key so the stress tests can assert it never leaks in pg_locks. Test-only.
const WriteAdvisoryLockKeyForTest = writeAdvisoryLockKey

// FamilyAdvisoryLockKeyForTest exposes the family lock's first key, which
// pg_locks reports as classid, so a test can observe a queued family lock.
// Test-only.
const FamilyAdvisoryLockKeyForTest = familyAdvisoryLockKey

// MaxStateValueBytesForTest exposes the state-value ceiling so a test can build
// an over-limit payload without restating the constant. Test-only.
const MaxStateValueBytesForTest = maxStateValueBytes

// FeedChannelForTest exposes the shared NOTIFY channel so a test can emit a
// raw notification onto the same channel the listener LISTENs on. Referencing
// the constant (rather than rebuilding the name) means a rename cannot leave a
// test quietly notifying a channel nobody hears. Test-only.
const FeedChannelForTest = feedChannel

// BuildGraphQuerySQLForTest exposes the internal SQL builder so
// explain-plan tests can render the SQL without going through a pgx
// round-trip. Keeps the production surface narrow while letting
// tests pin query shape and verify index usage. Test-only.
func BuildGraphQuerySQLForTest(q store.GraphQuery, countOnly bool) (sqlText string, args []any) {
	sqlText, args, err := buildGraphQuerySQL(q, countOnly)
	if err != nil {
		panic(err)
	}
	return sqlText, args
}

// BuildEntityListSQLForTest exposes the SQL [Store.ListEntitiesPage] issues
// for q, cursor and LIMIT included, so EXPLAIN tests can check the plan of
// each face selection. Test-only.
func BuildEntityListSQLForTest(t *testing.T, q store.EntityQuery) (sqlText string, args []any) {
	t.Helper()
	sqlText, args, err := entityPageSQL(q, entityListColumns)
	if err != nil {
		t.Fatalf("entity page sql: %v", err)
	}
	return sqlText, args
}

// BuildEntityHeaderPageSQLForTest exposes the SQL
// [Store.ListEntityHeadersPage] issues for q. Test-only.
func BuildEntityHeaderPageSQLForTest(t *testing.T, q store.EntityQuery) (sqlText string, args []any) {
	t.Helper()
	sqlText, args, err := entityPageSQL(q, entityHeaderColumns)
	if err != nil {
		t.Fatalf("entity header page sql: %v", err)
	}
	return sqlText, args
}

// GetEntitySQLForTest is the SQL [Store.GetEntity] issues. Test-only.
const GetEntitySQLForTest = getEntitySQL

// BuildHighestIDSQLForTest exposes the SQL [Store.HighestID] issues for
// prefix. Test-only.
func BuildHighestIDSQLForTest(prefix string) (sqlText string, args []any) {
	return buildHighestIDSQL(prefix)
}

// BuildRangeListSQLForTest exposes the SQL [ElementRanges.ListRange] issues,
// for the range EXPLAIN tests.
func BuildRangeListSQLForTest(
	scope store.ElementScope, r store.ElementRange, l store.RangeList,
) (sqlText string, args []any, err error) {
	plan, err := elementnaive.Plan(scope, r)
	if err != nil {
		return "", nil, err
	}
	return buildRangeListSQL(plan, l)
}

// BuildMatchingFacesSQLForTest exposes the SQL [Store.MatchingFaces] issues,
// so EXPLAIN tests can check the shape the traversal path actually runs.
func BuildMatchingFacesSQLForTest(q store.GraphQuery, ids []string) (sqlText string, args []any) {
	sqlText, args, err := buildMatchingFacesSQL(q, ids)
	if err != nil {
		panic(err)
	}
	return sqlText, args
}

// SweepNowWithWrite is [Store.SweepNow] with write run after the tick has
// read its entity candidates and before it captures them.
func (s *Store) SweepNowWithWrite(
	ctx context.Context, p store.ProjectionProvider, cfg store.SweepConfig, write func(),
) error {
	pool, ok := unwrapDB(s.db).(*pgxpool.Pool)
	if !ok {
		return errors.New("pgstore: SweepNowWithWrite needs a store built over a *pgxpool.Pool")
	}
	sw := &sweep{pool: pool, provider: p, cfg: sweepDefaults(cfg), beforeCapture: write}
	return sw.tick(ctx)
}

// SweepNow runs exactly one reconciliation tick synchronously, so a test can
// capture versions without waiting out a ticker interval. Test-only; the
// sqlitestore counterpart has the same signature.
func (s *Store) SweepNow(ctx context.Context, p store.ProjectionProvider, cfg store.SweepConfig) error {
	pool, ok := unwrapDB(s.db).(*pgxpool.Pool)
	if !ok {
		return errors.New("pgstore: SweepNow needs a store built over a *pgxpool.Pool")
	}
	sw := &sweep{pool: pool, provider: p, cfg: sweepDefaults(cfg)}
	if err := sw.tick(ctx); err != nil {
		return err
	}
	// tick skips silently when another session holds the sweep lock, which a
	// test would otherwise see only as "no version was captured".
	if sw.consecutiveSkips > 0 {
		return errors.New("pgstore: SweepNow skipped; another session holds the sweep lock")
	}
	return nil
}

// SetIteratorPageSizeForTest shrinks the page store iterators read per
// statement, restoring it on cleanup, so small fixtures cross page
// boundaries. Test-only.
func SetIteratorPageSizeForTest(t *testing.T, n int) {
	t.Helper()
	prev := iteratorPageSize.Load()
	iteratorPageSize.Store(int64(n))
	t.Cleanup(func() { iteratorPageSize.Store(prev) })
}

// HealSearchTitlesForTest runs one search_title heal pass synchronously; full
// checks every row, as the first pass after open does.
func HealSearchTitlesForTest(ctx context.Context, db DBTX, full bool) error {
	return healSearchTitles(ctx, db, full)
}

// ReindexMentionsForTest runs one mention reindex pass synchronously.
func ReindexMentionsForTest(ctx context.Context, s *Store) error {
	return reindexMentions(ctx, s.session)
}

// BuildVisibleSearchSQLForTest exposes buildVisibleSearchSQL for the
// search EXPLAIN test (first page, no keyset).
func BuildVisibleSearchSQLForTest(
	t *testing.T, q search.Query, scope map[string]search.TypeScope, pageLimit int,
) (sqlText string, args []any) {
	t.Helper()
	sqlText, args, anyVisible, err := buildVisibleSearchSQL(q, scope, nil, pageLimit)
	if err != nil || !anyVisible {
		t.Fatalf("buildVisibleSearchSQL: visible=%v err=%v", anyVisible, err)
	}
	return sqlText, args
}

// BuildSearchSQLForTest exposes buildSearchSQL for the search EXPLAIN test.
func BuildSearchSQLForTest(needle string, limit int, w store.WorldScope) (sqlText string, args []any) {
	return buildSearchSQL(needle, limit, w)
}

// IntegerExprForTest exposes integerExpr, so a test can run it on raw JSON
// texts no Go encoder writes.
func IntegerExprForTest(txt, jsn string) string { return integerExpr(txt, jsn) }

// UnmarshalPropsForTest exposes unmarshalProps, the decode every read uses.
func UnmarshalPropsForTest(raw []byte) (map[string]any, error) { return unmarshalProps(raw) }

// BuildAlongSQLForTest exposes the statement [Store.Rollup] issues for an
// along query. Test-only.
func BuildAlongSQLForTest(q store.RollupQuery) (sqlText string, args []any, err error) {
	return buildAlongSQL(q, store.AlongLevels(q.Along))
}

// BuildSiblingsSQLForTest exposes the statement [Store.Rollup] issues for
// a siblings query. Test-only.
func BuildSiblingsSQLForTest(q store.RollupQuery) (sqlText string, args []any, err error) {
	return buildSiblingsSQL(q)
}

// RollupStatementTimeoutSettingForTest reads statement_timeout inside the
// transaction a roll-up statement runs in. Test-only.
func RollupStatementTimeoutSettingForTest(ctx context.Context, s *Store) (string, error) {
	var got string
	err := boundedDB{s.session}.query(ctx, "SELECT current_setting('statement_timeout')", nil, func(rows pgx.Rows) error {
		return rows.Scan(&got)
	})
	return got, err
}

// SetRollupStatementTimeoutForTest shrinks [RollupStatementTimeout] for the
// test's duration.
func SetRollupStatementTimeoutForTest(t interface{ Cleanup(func()) }, d time.Duration) {
	prev := rollupStatementTimeout.Load()
	rollupStatementTimeout.Store(int64(d))
	t.Cleanup(func() { rollupStatementTimeout.Store(prev) })
}

// LockObjectShared takes a writer's lock on the object for sum in schema,
// the same lock an attachment write holds until it commits.
func LockObjectShared(ctx context.Context, tx pgx.Tx, schema, sum string) error {
	return lockObject(ctx, tx, schema, sum, true)
}
