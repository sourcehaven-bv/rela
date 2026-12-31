package sqlitestore

import (
	"context"
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
)

// GraphGroupHeaders implements [store.GroupPager] with the statement pgstore
// uses. A query whose names cannot be rendered safely, or whose group or sort
// keys hold a value SQL would read differently from Go, is grouped from
// graphquerynaive instead.
func (s graphReader) GraphGroupHeaders(
	ctx context.Context, q store.GraphQuery, spec store.GroupSpec,
) (store.GroupPage, error) {
	if err := store.ValidateGroupQuery(q, spec); err != nil {
		return store.GroupPage{}, err
	}
	if err := graphquerynaive.CheckEndpointShape(q); err != nil {
		return store.GroupPage{}, err
	}
	probe := q
	probe.OrderBy = store.GroupOrder(q, spec)
	sqlText, args, ok := buildGraphGroupSQL(q, spec)
	if !ok || orderIsInexact(ctx, s.q(), probe) {
		var rows []store.EntityHeader
		for h, err := range headersOf(graphquerynaive.Run(ctx, s.reads(), probe)) {
			if err != nil {
				return store.GroupPage{}, err
			}
			rows = append(rows, h)
		}
		return store.GroupRows(rows, spec), nil
	}
	rows, err := collectRows(ctx, s.q(), sqlText, args, scanGroupedRow)
	if err != nil {
		return store.GroupPage{}, fmt.Errorf("sqlitestore: graph group: %w", err)
	}
	return store.FoldGroupedRows(rows, spec), nil
}

func scanGroupedRow(sc scanner) (store.GroupedRow, error) {
	var g store.GroupedRow
	h, err := scanEntityHeader(scanTail{sc: sc, tail: []any{&g.Total, &g.Rank}})
	g.Header = h
	return g, err
}

// scanTail lets scanEntityHeader read the leading header columns of a row
// that carries more columns after them.
type scanTail struct {
	sc   scanner
	tail []any
}

func (s scanTail) Scan(dest ...any) error {
	return s.sc.Scan(append(dest, s.tail...)...)
}

// buildGraphGroupSQL renders a grouped read over [graphSource], as pgstore's
// does. ok is false when a name could not be rendered safely.
func buildGraphGroupSQL(q store.GraphQuery, spec store.GroupSpec) (sqlText string, args []any, ok bool) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	with, source := graphSource(b, q, typeArg, "")
	partition := make([]string, len(spec.By))
	groupOrder := make([]string, len(spec.By))
	for i, k := range spec.By {
		partition[i] = txtExpr("e", b.jsonPath(k.Property))
		groupOrder[i] = orderKeySQL(b, "e", k)
	}
	rowOrder := make([]string, 0, len(q.OrderBy)+1)
	for _, k := range q.OrderBy {
		rowOrder = append(rowOrder, orderKeySQL(b, "e", k))
	}
	rowOrder = append(rowOrder, "e.id ASC")
	part := strings.Join(partition, ", ")
	var sb strings.Builder
	sb.WriteString(withClause(with))
	sb.WriteString("SELECT " + graphSelectLists[graphSelectHeaders] + ", e.g_total, e.g_rank FROM (SELECT e.*")
	sb.WriteString(", ROW_NUMBER() OVER (PARTITION BY " + part + " ORDER BY " + strings.Join(rowOrder, ", ") + ") AS g_rn")
	sb.WriteString(", count(*) OVER (PARTITION BY " + part + ") AS g_total")
	sb.WriteString(", DENSE_RANK() OVER (ORDER BY " + strings.Join(groupOrder, ", ") + ") AS g_rank")
	sb.WriteString(" FROM " + source + ") e")
	sb.WriteString(" WHERE e.g_rn <= " + b.arg(max(spec.PerGroup, 1)))
	sb.WriteString(" AND e.g_rank <= " + b.arg(spec.MaxGroups+1))
	sb.WriteString(" ORDER BY e.g_rank, e.g_rn")
	return sb.String(), b.args, !b.unsafe
}
