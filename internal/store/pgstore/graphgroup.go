package pgstore

import (
	"context"
	"fmt"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/store"
)

// GraphGroupHeaders implements [store.GroupPager] in one statement: window
// functions over the graph source number the rows of each group, count them
// and rank the groups. A row past PerGroup is kept only when it is a group's
// first, to carry the count of a counts-only read.
func (s graphReader) GraphGroupHeaders(
	ctx context.Context, q store.GraphQuery, spec store.GroupSpec,
) (store.GroupPage, error) {
	if err := store.ValidateGroupQuery(q, spec); err != nil {
		return store.GroupPage{}, err
	}
	if err := checkGraphQueryScope(q); err != nil {
		return store.GroupPage{}, err
	}
	sqlText, args, err := buildGraphGroupSQL(q, spec)
	if err != nil {
		return store.GroupPage{}, err
	}
	rows, err := queryAll(ctx, graphDB(s.session, q), sqlText, args, scanGroupedRow)
	if err != nil {
		return store.GroupPage{}, fmt.Errorf("pgstore: graph group: %w", err)
	}
	return store.FoldGroupedRows(rows, spec), nil
}

func scanGroupedRow(row scanner) (store.GroupedRow, error) {
	var g store.GroupedRow
	h, err := scanEntityHeader(scanTail{row: row, tail: []any{&g.Total, &g.Rank}})
	g.Header = h
	return g, err
}

// scanTail lets scanEntityHeader read the leading header columns of a row
// that carries more columns after them.
type scanTail struct {
	row  scanner
	tail []any
}

func (s scanTail) Scan(dest ...any) error {
	return s.row.Scan(append(dest, s.tail...)...)
}

// buildGraphGroupSQL renders a grouped read over [graphSource]. Group keys
// partition on the property's text form; the group order and the in-group
// order reuse [orderKeySQL], so they agree with a paged read of q.
func buildGraphGroupSQL(q store.GraphQuery, spec store.GroupSpec) (sqlText string, args []any, err error) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	with, source := graphSource(b, q, typeArg, "")
	if b.err != nil {
		return "", nil, b.err
	}
	partition := make([]string, len(spec.By))
	groupOrder := make([]string, len(spec.By))
	for i, k := range spec.By {
		partition[i] = "(e.properties ->> " + quoteLiteral(k.Property) + ")"
		groupOrder[i] = orderKeySQL(b, k)
	}
	rowOrder := make([]string, 0, len(q.OrderBy)+1)
	for _, k := range q.OrderBy {
		rowOrder = append(rowOrder, orderKeySQL(b, k))
	}
	rowOrder = append(rowOrder, "e.id ASC")
	part := strings.Join(partition, ", ")
	var sb strings.Builder
	sb.WriteString(withClause(with))
	sb.WriteString("SELECT " + graphSelectLists[graphSelectHeaders] + ", e.g_total, e.g_rank FROM (SELECT e.*")
	sb.WriteString(", row_number() OVER (PARTITION BY " + part + " ORDER BY " + strings.Join(rowOrder, ", ") + ") AS g_rn")
	sb.WriteString(", count(*) OVER (PARTITION BY " + part + ") AS g_total")
	sb.WriteString(", dense_rank() OVER (ORDER BY " + strings.Join(groupOrder, ", ") + ") AS g_rank")
	sb.WriteString(" FROM " + source + ") e")
	sb.WriteString(" WHERE e.g_rn <= " + b.arg(max(spec.PerGroup, 1)))
	sb.WriteString(" AND e.g_rank <= " + b.arg(spec.MaxGroups+1))
	sb.WriteString(" ORDER BY e.g_rank, e.g_rn")
	if b.err != nil {
		return "", nil, b.err
	}
	return sb.String(), b.args, nil
}
