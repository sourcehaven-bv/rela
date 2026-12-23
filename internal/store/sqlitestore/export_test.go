package sqlitestore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/elementnaive"
)

// Test-only accessors. They live here so the sweep can be driven a tick at a
// time without widening the package's real API for it, and without a test
// having to wait out a ticker interval.

// SweepNow runs exactly one reconciliation tick synchronously.
func (s *Store) SweepNow(ctx context.Context, p store.ProjectionProvider, cfg store.SweepConfig) error {
	return sweepNow(ctx, s, p, cfg)
}

// SweepNowWithWrite is [Store.SweepNow] with write run after the tick has
// read its entity candidates and before it captures them.
func (s *Store) SweepNowWithWrite(
	ctx context.Context, p store.ProjectionProvider, cfg store.SweepConfig, write func(),
) error {
	sw := &sweep{store: s, provider: p, cfg: sweepDefaults(cfg), beforeCapture: write}
	return sw.tick(ctx)
}

// ExplainGraphQuery returns SQLite's EXPLAIN QUERY PLAN for the statement
// GraphQuery would run for q, one detail line per plan node.
func (s *Store) ExplainGraphQuery(ctx context.Context, q store.GraphQuery) (string, error) {
	sqlText, args, _ := buildGraphQuerySQL(q, graphSelectRows)
	return s.explain(ctx, sqlText, args)
}

// ExplainMatchingFaces is ExplainGraphQuery for MatchingFaces over ids.
func (s *Store) ExplainMatchingFaces(ctx context.Context, q store.GraphQuery, ids []string) (string, error) {
	sqlText, args, _ := buildMatchingFacesSQL(q, ids)
	return s.explain(ctx, sqlText, args)
}

// ExplainRangeList is ExplainGraphQuery for the statement
// [ElementRanges.ListRange] runs.
func (s *Store) ExplainRangeList(
	ctx context.Context, scope store.ElementScope, r store.ElementRange, l store.RangeList,
) (string, error) {
	plan, err := elementnaive.Plan(scope, r)
	if err != nil {
		return "", err
	}
	sqlText, args, _ := buildRangeListSQL(plan, l)
	return s.explain(ctx, sqlText, args)
}

// RendersRangeNatively reports whether [ElementRanges] answers a request in
// SQL rather than through its elementnaive fallback. An invalid request
// counts as native: both refuse it the same way, before any read.
func RendersRangeNatively(scope store.ElementScope, r store.ElementRange) bool {
	plan, err := elementnaive.Plan(scope, r)
	if err != nil || plan.Empty() {
		return true
	}
	_, _, ok := buildRangeSumSQL(plan)
	return ok
}

// ExplainEntityPage is ExplainGraphQuery for the page ListEntitiesPage reads
// for q, cursor and LIMIT included.
func (s *Store) ExplainEntityPage(ctx context.Context, q store.EntityQuery) (string, error) {
	sqlText, args, err := entityPageSQL(q, entityColumns)
	if err != nil {
		return "", err
	}
	return s.explain(ctx, sqlText, args)
}

// ExplainEntityHeaderPage is ExplainEntityPage for the page
// ListEntityHeadersPage reads. It fails if that SQL selects the content
// column.
func (s *Store) ExplainEntityHeaderPage(ctx context.Context, q store.EntityQuery) (string, error) {
	sqlText, args, err := entityPageSQL(q, entityHeaderColumns)
	if err != nil {
		return "", err
	}
	if strings.Contains(sqlText, "content") {
		return "", fmt.Errorf("header page selects content: %s", sqlText)
	}
	return s.explain(ctx, sqlText, args)
}

// ExplainGetEntity is ExplainGraphQuery for GetEntity(ref).
func (s *Store) ExplainGetEntity(ctx context.Context, ref entity.Ref) (string, error) {
	return s.explain(ctx, getEntitySQL, []any{ref.ID, string(ref.Face)})
}

// BuildHighestIDSQLForTest exposes the SQL [Store.HighestID] issues for
// prefix. Test-only.
func BuildHighestIDSQLForTest(prefix string) (sqlText string, args []any) {
	return buildHighestIDSQL(prefix)
}

// ExplainHighestID is ExplainGraphQuery for HighestID(prefix).
func (s *Store) ExplainHighestID(ctx context.Context, prefix string) (string, error) {
	sqlText, args := buildHighestIDSQL(prefix)
	return s.explain(ctx, sqlText, args)
}

func (s *Store) explain(ctx context.Context, sqlText string, args []any) (string, error) {
	lines, err := collectRows(ctx, s.q(), "EXPLAIN QUERY PLAN "+sqlText, args, func(sc scanner) (string, error) {
		var id, parent, unused int
		var detail string
		return detail, sc.Scan(&id, &parent, &unused, &detail)
	})
	return strings.Join(lines, "\n"), err
}

// Indexes returns every index on entities, name to stored CREATE text.
func (s *Store) Indexes(ctx context.Context) (map[string]string, error) {
	rows, err := collectRows(ctx, s.q(),
		`SELECT name, coalesce(sql, '') FROM sqlite_schema WHERE type = 'index' AND tbl_name = 'entities'`, nil,
		func(sc scanner) ([2]string, error) {
			var row [2]string
			return row, sc.Scan(&row[0], &row[1])
		})
	out := map[string]string{}
	for _, r := range rows {
		out[r[0]] = r[1]
	}
	return out, err
}

// ExecRaw runs a statement outside the store's API, to set up schema drift.
func (s *Store) ExecRaw(ctx context.Context, sqlText string) error {
	_, err := s.db.ExecContext(ctx, sqlText)
	return err
}

// GraphQueryPushesDownForTest reports whether q renders as one SQL
// statement rather than falling back to graphquerynaive.
func GraphQueryPushesDownForTest(q store.GraphQuery) bool {
	_, _, ok := buildGraphQuerySQL(q, graphSelectRows)
	return ok
}

// ExplainAlongLevelForTest is the query plan of the first level statement
// of q's walk, on a connection holding the seen table.
func (s *Store) ExplainAlongLevelForTest(ctx context.Context, q store.RollupQuery) (plan string, err error) {
	lvl, ok := buildAlongLevelSQL(q, store.AlongLevels(q.Along)[0])
	if !ok {
		return "", errors.New("along level does not render")
	}
	seen, err := openAlongSeen(ctx, s.session)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, seen.close(ctx)) }()
	args := append([]any{"[]", 1}, lvl.args[2:]...)
	lines, err := collectRows(ctx, seen.raw, "EXPLAIN QUERY PLAN "+lvl.sql, args, func(sc scanner) (string, error) {
		var id, parent, unused int
		var detail string
		return detail, sc.Scan(&id, &parent, &unused, &detail)
	})
	return strings.Join(lines, "\n"), err
}

// SetRollupTimeoutForTest shrinks [RollupTimeout] for the test's duration.
func SetRollupTimeoutForTest(t interface{ Cleanup(func()) }, d time.Duration) {
	prev := rollupTimeout.Load()
	rollupTimeout.Store(int64(d))
	t.Cleanup(func() { rollupTimeout.Store(prev) })
}
