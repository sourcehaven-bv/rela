package pgstore

import (
	"context"
	"fmt"
	"iter"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// GraphQuery is the SQL-native implementation of [store.GraphQueryer].
// Builds a single query (one recursive CTE per active transitive
// expansion + WHERE EXISTS for the predicate match) and streams rows.
//
// When no predicate is configured the query collapses to a plain
// SELECT by type; when only one of HasInbound / HasOutbound is set,
// only that EXISTS clause is emitted. Both nil → degenerate
// "everything of this type" answer (covered by the conformance suite).
// checkGraphQueryScope is the single place a graph-query restriction lives.
// World scoping is implemented in SQL as of PR-C; what remains here is the
// EndpointMatch nesting bound.
//
// The bound is enforced by REFUSING the whole query, not by rendering the
// too-deep arm unsatisfiable. An unsatisfiable arm is sound only under a
// positive EXISTS: nested inside a NEGATED predicate it inverts to
// `NOT EXISTS(... AND FALSE)`, which is TRUE for every row of the type — so
// the guard against a pathological query would itself become a row-gate
// bypass. Refusing matches graphquerynaive, which errors on the same input.
func checkGraphQueryScope(q store.GraphQuery) error {
	return graphquerynaive.CheckEndpointShape(q)
}

func (s *Store) GraphQuery(ctx context.Context, q store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	if err := checkGraphQueryScope(q); err != nil {
		return func(yield func(*entity.Entity, error) bool) { yield(nil, err) }
	}
	return graphPages(ctx, graphDB(s, q), q, graphSelectRows, scanEntity,
		(*entity.Entity).Ref, "pgstore: graph query")
}

// CountMatched implements store.MatchedCounter: GraphCount's first statement
// alone. A list page needs only the scoped count, and the second statement
// GraphCount would run — the type's world-wide total — is the expensive one.
// With a roll-up leaf the count runs the leaf's walk for every candidate of
// the type, so its cost follows the population (accepted debt, design gap
// 3.5); a statement timeout bounds it.
func (s *Store) CountMatched(ctx context.Context, q store.GraphQuery) (int, error) {
	if err := checkGraphQueryScope(q); err != nil {
		return 0, err
	}
	matchedSQL, matchedArgs, err := buildGraphQuerySQL(q, true)
	if err != nil {
		return 0, err
	}
	matched, err := countMatched(ctx, s, q, matchedSQL, matchedArgs)
	if err != nil {
		return 0, fmt.Errorf("pgstore: graph count (matched): %w", err)
	}
	return matched, nil
}

// countMatched runs the matched-count statement of q, under
// [RollupStatementTimeout] when q's Where holds a roll-up leaf.
func countMatched(ctx context.Context, s *Store, q store.GraphQuery, sqlText string, args []any) (int, error) {
	var matched int
	if store.HasRollupLeaf(q.Where) {
		err := boundedDB{s: s}.query(ctx, sqlText, args, func(rows pgx.Rows) error { return rows.Scan(&matched) })
		return matched, err
	}
	return matched, s.db.QueryRow(ctx, sqlText, args...).Scan(&matched)
}

// GraphQueryHeaders implements store.GraphHeaderQueryer: GraphQuery's
// predicate evaluation with the content column projected away, so a list
// page's filter/sort/paginate pass over a whole type never transfers the
// bodies it will not render (TKT-1U8XYN).
func (s *Store) GraphQueryHeaders(ctx context.Context, q store.GraphQuery) iter.Seq2[store.EntityHeader, error] {
	if err := checkGraphQueryScope(q); err != nil {
		return func(yield func(store.EntityHeader, error) bool) { yield(store.EntityHeader{}, err) }
	}
	return graphPages(ctx, graphDB(s, q), q, graphSelectHeaders, scanEntityHeader,
		func(h store.EntityHeader) entity.Ref { return entity.Ref{ID: h.ID, Face: h.Face} },
		"pgstore: graph query headers")
}

// graphPages reads a row query's result with no connection held across a
// yield (see defaultIteratorPageSize).
//
// A query that leaves the order to the store is read in keyset pages on id.
// One that sets its own Limit, Offset or OrderBy is read whole in one
// statement: the caller's Limit already bounds it, and data-entry, the one
// caller that sorts, always pages. Keyset paging over a caller's sort keys
// would have to reproduce their null placement and declared-value ranks. A
// caller that sorts or offsets WITHOUT a Limit is therefore unbounded in
// memory; none does today.
func graphPages[T any](
	ctx context.Context, db DBTX, q store.GraphQuery, sel graphSelect,
	scan func(scanner) (T, error), key func(T) entity.Ref, errPrefix string,
) iter.Seq2[T, error] {
	if q.Limit > 0 || q.Offset > 0 || len(q.OrderBy) > 0 {
		return yieldAll(func() ([]T, error) {
			sqlText, args, err := buildGraphQuerySQLSelect(q, sel)
			if err != nil {
				return nil, err
			}
			items, err := queryAll(ctx, db, sqlText, args, scan)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", errPrefix, err)
			}
			return items, nil
		})
	}
	return pagedSeq(func(after *entity.Ref) ([]T, *entity.Ref, error) {
		sqlText, args, err := buildGraphQueryPageSQL(q, sel, after)
		if err != nil {
			return nil, nil, err
		}
		items, next, err := queryPage(ctx, db, sqlText, args, pagePlan{}, scan, key)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", errPrefix, err)
		}
		return items, next, nil
	})
}

// GraphCount runs the predicate query as `SELECT count(*)` and a
// separate unconditional count of entities of the type. Two
// round-trips beats one COUNT FILTER because both rely on the same
// recursive CTE shape — duplicating the WITH RECURSIVE inside a
// single FILTER expression saves nothing.
func (s *Store) GraphCount(ctx context.Context, q store.GraphQuery) (matched, total int, err error) {
	if scopeErr := checkGraphQueryScope(q); scopeErr != nil {
		return 0, 0, scopeErr
	}
	matchedSQL, matchedArgs, err := buildGraphQuerySQL(q, true)
	if err != nil {
		return 0, 0, err
	}
	if matched, err = countMatched(ctx, s, q, matchedSQL, matchedArgs); err != nil {
		return 0, 0, fmt.Errorf("pgstore: graph count (matched): %w", err)
	}
	totalSQL, totalArgs := buildGraphTotalSQL(q)
	if err = s.db.QueryRow(ctx, totalSQL, totalArgs...).Scan(&total); err != nil {
		return 0, 0, fmt.Errorf("pgstore: graph count (total): %w", err)
	}
	return matched, total, nil
}

// buildGraphTotalSQL counts the entities of the type that are IN SCOPE,
// which is the denominator GraphCount reports beside the matched count.
//
// It must be world-scoped for the same reason the matched count is
// (RR-EHER1V): existence in a world is the publication bit, so an
// unscoped denominator tells a published-world surface how many
// unpublished drafts exist — the exact leak worlds are meant to close.
func buildGraphTotalSQL(q store.GraphQuery) (sqlText string, args []any) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	scope, distinctOn, _ := graphWorldScope(b, q)
	agg := "count(*)"
	if distinctOn != "" {
		agg = "count(DISTINCT e.id)"
	}
	return "SELECT " + agg + " FROM entities e WHERE e.type = " + typeArg + " AND " + scope, b.args
}

// MatchingFaces runs the predicate query restricted to the candidate id set
// via `e.id = ANY($ids)` and returns each matching (id, face) row, per
// [store.GraphQueryer.MatchingFaces]. Push-down: a single SQL round trip
// regardless of |ids|.
func (s *Store) MatchingFaces(
	ctx context.Context, q store.GraphQuery, ids []string,
) (map[string][]entity.Face, error) {
	if err := checkGraphQueryScope(q); err != nil {
		return nil, err
	}
	out := make(map[string][]entity.Face)
	if len(ids) == 0 {
		return out, nil
	}
	sqlText, args, err := buildMatchingFacesSQL(q, ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("pgstore: matching faces: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, face string
		if err := rows.Scan(&id, &face); err != nil {
			return nil, fmt.Errorf("pgstore: matching faces scan: %w", err)
		}
		out[id] = append(out[id], entity.Face(face))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgstore: matching faces: %w", err)
	}
	for id, faces := range out {
		out[id] = store.SortedFaces(faces)
	}
	return out, nil
}

// buildMatchingFacesSQL builds the same query shape as
// [buildGraphQuerySQL] but selects only `e.id, e.face` and restricts the
// candidate set via `e.id = ANY(:ids)`. Parameterised — ids never
// reaches the SQL text.
func buildMatchingFacesSQL(q store.GraphQuery, ids []string) (sqlText string, args []any, err error) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	// World-scoped RESULT rows (TKT-WAV8XP PR-C); relation traversal
	// stays tail-unscoped to match graphquerynaive over ListRelations,
	// and the recursive CTE seeds stay un-worlded on purpose (Q5).
	with, source := graphSource(b, q, typeArg, "e.id = ANY("+b.arg(ids)+")")
	if b.err != nil {
		return "", nil, b.err
	}
	return withClause(with) + "SELECT e.id, e.face FROM " + source, b.args, nil
}

// MatchingFacesBatch implements [store.GraphQueryer.MatchingFacesBatch] in
// one statement: one UNION ALL branch per probe, each built like
// [buildMatchingFacesSQL] under its own CTE prefix and tagged with its
// probe index.
func (s *Store) MatchingFacesBatch(
	ctx context.Context, probes []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	out := make([]map[string][]entity.Face, len(probes))
	for i, p := range probes {
		if err := checkGraphQueryScope(p.Query); err != nil {
			return nil, err
		}
		out[i] = make(map[string][]entity.Face)
	}
	sqlText, args, err := buildMatchingFacesBatchSQL(probes)
	if err != nil || sqlText == "" {
		return out, err
	}
	rows, err := s.db.Query(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("pgstore: matching faces batch: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var probe int
		var id, face string
		if err := rows.Scan(&probe, &id, &face); err != nil {
			return nil, fmt.Errorf("pgstore: matching faces batch scan: %w", err)
		}
		if probe < 0 || probe >= len(out) {
			return nil, fmt.Errorf("pgstore: matching faces batch: row for unknown probe %d", probe)
		}
		out[probe][id] = append(out[probe][id], entity.Face(face))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgstore: matching faces batch: %w", err)
	}
	for _, m := range out {
		for id, faces := range m {
			m[id] = store.SortedFaces(faces)
		}
	}
	return out, nil
}

// buildMatchingFacesBatchSQL renders the statement of
// [Store.MatchingFacesBatch], or "" when no probe has ids.
func buildMatchingFacesBatchSQL(probes []store.FaceProbe) (sqlText string, args []any, err error) {
	b := &sqlBuilder{}
	var with, branches []string
	for i, p := range probes {
		if len(p.IDs) == 0 {
			continue
		}
		typeArg := b.arg(p.Query.EntityType)
		w, source := graphSourcePrefixed(b, "p"+strconv.Itoa(i)+"_", p.Query, typeArg, "e.id = ANY("+b.arg(p.IDs)+")")
		with = append(with, w...)
		branches = append(branches, "SELECT "+strconv.Itoa(i)+", e.id, e.face FROM "+source)
	}
	if b.err != nil {
		return "", nil, b.err
	}
	if len(branches) == 0 {
		return "", nil, nil
	}
	return withClause(with) + strings.Join(branches, "\nUNION ALL\n"), b.args, nil
}

// buildPredicatePartsPrefixed emits the CTE definitions and the WHERE-clause
// conjuncts shared by [buildMatchingFacesSQL] and [buildGraphQuerySQL] —
// relation predicates (as EXISTS / NOT EXISTS) and property predicates
// (as jsonb comparisons). Kept in one place so the two query shapes
// cannot drift. Every CTE name is prefixed, so several queries' predicates
// can share one statement (the field grants of a visible search, the path
// steps of a roll-up); a lone query passes "".
//
// The conjuncts come back in two groups because a world ranks between them
// (BUG-2SKLD3). pre trims the CANDIDATE faces before the rank: the relation
// predicates, which depend on the id alone, and Any, whose branch face sets
// are documented as candidate filters. post tests the PRIME the world picked:
// Props and Narrowing. Filtering the faces on those first would let a
// lower-ranked face answer for an entity whose prime fails the filter.
func buildPredicatePartsPrefixed(
	b *sqlBuilder, prefix string, q store.GraphQuery, typeArg string,
) (with, pre, post []string) {
	if q.HasInbound != nil {
		w, ex := buildGatePredicateSQL(b, prefix+"in", *q.HasInbound, typeArg, store.DirectionIncoming, q.Faces)
		with = append(with, w...)
		pre = append(pre, gateCond("e", ex, q.HasInbound.Negate))
	}
	if q.HasOutbound != nil {
		w, ex := buildGatePredicateSQL(b, prefix+"out", *q.HasOutbound, typeArg, store.DirectionOutgoing, q.Faces)
		with = append(with, w...)
		pre = append(pre, gateCond("e", ex, q.HasOutbound.Negate))
	}
	for i, rel := range q.Related {
		w, ex := buildPredicateSQL(b, prefix+relatedPrefix(i), rel.Pred, typeArg, relatedDirection(rel), q.Faces)
		with = append(with, w...)
		pre = append(pre, existsCond(ex, rel.Pred.Negate))
	}
	if len(q.Any) > 0 {
		w, cond := buildAnySQL(b, prefix+"any", q.Any, typeArg, q.Faces)
		with = append(with, w...)
		pre = append(pre, cond)
	}
	for _, p := range q.Props {
		post = append(post, propCond(b, p))
	}
	if len(q.Narrowing) > 0 {
		post = append(post, buildNarrowingSQL(b, q.Narrowing))
	}
	if q.Where != nil {
		cb := condBuilder{b: b, prefix: prefix + "wh", typeArg: typeArg, sel: q.Faces}
		post = append(post, cb.render(*q.Where))
		with = append(with, cb.with...)
	}
	return with, pre, post
}

// condBuilder renders a [store.GraphQuery.Where] tree. It sits with the
// post conjuncts because Where is tested on the prime, like Props; its
// relation leaves depend on the id alone, so they are exact there too.
// Each relation leaf gets its own CTE prefix (prefix + a counter), so any
// number of them share one WITH clause.
type condBuilder struct {
	b       *sqlBuilder
	prefix  string
	typeArg string
	sel     store.FaceSelection
	with    []string
	n       int
}

// render returns c as one SQL boolean that is never NULL where it matters:
// the operand of a NOT is wrapped in COALESCE(..., FALSE), because a leaf
// over an absent key may be NULL and `NOT NULL` would drop a row the
// two-valued reading keeps (see [store.Cond]). Under AND and OR a NULL
// already behaves as false in WHERE. A subtree with a roll-up leaf is the
// exception: it is NULL when a leaf in it is absent (see rollupStrict).
func (cb *condBuilder) render(c store.Cond) string {
	if store.HasRollupLeaf(&c) {
		return "(" + cb.rollupStrict(c) + " = 1)"
	}
	switch c.Op {
	case store.CondProp:
		return propCond(cb.b, c.Prop)
	case store.CondRelated:
		prefix := cb.prefix + strconv.Itoa(cb.n) + "_"
		cb.n++
		w, ex := buildPredicateSQL(cb.b, prefix, c.Rel.Pred, cb.typeArg, relatedDirection(c.Rel), cb.sel)
		cb.with = append(cb.with, w...)
		return existsCond(ex, c.Rel.Pred.Negate)
	case store.CondNot:
		if len(c.Args) != 1 {
			return cb.b.fail(store.ValidateCond(c))
		}
		return "(NOT COALESCE(" + cb.render(c.Args[0]) + ", FALSE))"
	case store.CondAnd, store.CondOr:
		if len(c.Args) == 0 {
			if c.Op == store.CondAnd {
				return "TRUE"
			}
			return "FALSE"
		}
		join := " AND "
		if c.Op == store.CondOr {
			join = " OR "
		}
		parts := make([]string, len(c.Args))
		for i, a := range c.Args {
			parts[i] = cb.render(a)
		}
		return "(" + strings.Join(parts, join) + ")"
	default:
		return cb.b.fail(store.ValidateCond(c))
	}
}

// graphSource renders what follows `SELECT <list> FROM ` in every graph
// query: the entity rows in scope that satisfy q, one per id, aliased e.
//
// In the default world each id has one row, so everything is one WHERE
// clause and the derived indexes apply as before. Under a world the primes
// are picked in an inner DISTINCT ON query over the candidates that pass pre,
// and post is applied to them outside it (see [buildPredicatePartsPrefixed]).
// idIn, when set, is an id restriction ANDed with pre. It may sit before the
// rank only because it depends on the id alone; a face-dependent conjunct
// passed here would reintroduce BUG-2SKLD3.
func graphSource(b *sqlBuilder, q store.GraphQuery, typeArg, idIn string) (with []string, source string) {
	return graphSourcePrefixed(b, "", q, typeArg, idIn)
}

// graphSourcePrefixed is [graphSource] with every CTE name prefixed, so
// several graph sources can share one statement (the path steps of a
// roll-up).
func graphSourcePrefixed(
	b *sqlBuilder, prefix string, q store.GraphQuery, typeArg, idIn string,
) (with []string, source string) {
	with, pre, post := buildPredicatePartsPrefixed(b, prefix, q, typeArg)
	scope, distinctOn, rankOrder := graphWorldScope(b, q)
	if (distinctOn == "") != (rankOrder == "") {
		panic("pgstore: graphWorldScope returned DISTINCT ON without its ORDER BY, or vice versa")
	}
	where := append([]string{scope, "e.type = " + typeArg}, pre...)
	if idIn != "" {
		where = append(where, idIn)
	}
	if distinctOn == "" {
		where = append(where, post...)
		return with, "entities e WHERE " + strings.Join(where, " AND ")
	}
	source = "(SELECT " + distinctOn + "e.* FROM entities e WHERE " + strings.Join(where, " AND ") + rankOrder + ") e"
	if len(post) > 0 {
		source += " WHERE " + strings.Join(post, " AND ")
	}
	return with, source
}

// graphSourceSeeded is [graphSourcePrefixed] restricted to the ids the
// subquery ids selects: the candidates and the seed of every entity closure
// the gate renders alike, so a gate costs its ids, not its type.
func graphSourceSeeded(
	b *sqlBuilder, prefix string, q store.GraphQuery, typeArg, ids string,
) (with []string, source string) {
	prev := b.closureSeed
	b.closureSeed = ids
	defer func() { b.closureSeed = prev }()
	return graphSourcePrefixed(b, prefix, q, typeArg, "e.id IN ("+ids+")")
}

// withClause renders the recursive CTE prefix, or nothing.
func withClause(with []string) string {
	if len(with) == 0 {
		return ""
	}
	return "WITH RECURSIVE " + strings.Join(with, ",\n") + "\n"
}

// buildNarrowingSQL renders [store.GraphQuery.Narrowing] as ONE conjunct: a
// disjunction of per-branch property conjunctions.
//
// It is a SEPARATE conjunct from buildAnySQL's, which is the whole point of
// the field being separate — folding caller branches into the Any disjunction
// would make them an alternative route to authorization rather than a
// restriction on top of it. See [store.GraphQuery.Narrowing].
//
// An empty branch renders TRUE (it constrains nothing), matching
// graphquerynaive's matchesNarrowing.
func buildNarrowingSQL(b *sqlBuilder, branches []store.NarrowBranch) string {
	parts := make([]string, 0, len(branches))
	for _, br := range branches {
		if len(br.Props) == 0 {
			parts = append(parts, "TRUE")
			continue
		}
		conj := make([]string, 0, len(br.Props))
		for _, p := range br.Props {
			conj = append(conj, propCond(b, p))
		}
		parts = append(parts, "("+strings.Join(conj, " AND ")+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// buildAnySQL renders [store.GraphQuery.Any] as ONE conjunct: a disjunction
// of per-branch `(EXISTS(relation) AND e.face = ANY(faces))` arms. It lands
// in the same WHERE clause the world's DISTINCT ON ranks over, so a branch's
// face set narrows the CANDIDATES before the rank — the filter-first
// semantics FaceIn already has, per branch. Shared by the graph queries and
// the visible-search disjunction so the two cannot drift.
func buildAnySQL(
	b *sqlBuilder, prefix string, branches []store.GraphBranch, typeArg string, sel store.FaceSelection,
) (with []string, cond string) {
	cond = branchesCond(b, "e", branches, func(i int, p store.RelationPredicate, dir store.Direction) string {
		side := "in"
		if dir == store.DirectionOutgoing {
			side = "out"
		}
		w, ex := buildGatePredicateSQL(b, fmt.Sprintf("%s%d_%s", prefix, i, side), p, typeArg, dir, sel)
		with = append(with, w...)
		return gateCond("e", ex, p.Negate)
	})
	return with, cond
}

// endpointAnySQL renders [store.EndpointPredicate.Any] on the endpoint row
// aliased alias. Every relation of a branch reads today's edges. Inside a gate
// that row is today's already, so it needs no check that the id is still its.
func endpointAnySQL(
	b *sqlBuilder, alias string, branches []store.GraphBranch, sel store.FaceSelection,
) string {
	return branchesCond(b, alias, branches, func(_ int, p store.RelationPredicate, dir store.Direction) string {
		outer := b.live
		b.live = true
		defer func() { b.live = outer }()
		_, ex := nestedPredicateSQL(b, alias, p, alias, dir, sel)
		if outer {
			return existsCond(ex, p.Negate)
		}
		return gateCond(alias, ex, p.Negate)
	})
}

// branchesCond renders branches on the row aliased alias as one disjunction.
// edge renders the condition of one relation of branch i.
func branchesCond(
	b *sqlBuilder, alias string, branches []store.GraphBranch,
	edge func(i int, p store.RelationPredicate, dir store.Direction) string,
) string {
	parts := make([]string, 0, len(branches))
	for i, br := range branches {
		var conj []string
		if br.HasInbound != nil {
			conj = append(conj, edge(i, *br.HasInbound, store.DirectionIncoming))
		}
		if br.HasOutbound != nil {
			conj = append(conj, edge(i, *br.HasOutbound, store.DirectionOutgoing))
		}
		if len(br.FaceIn) > 0 {
			vals := make([]string, len(br.FaceIn))
			for j, f := range br.FaceIn {
				vals[j] = f.String()
			}
			conj = append(conj, alias+".face = ANY("+b.arg(vals)+")")
		}
		conj = append(conj, branchPropConds(b, alias, br.Props)...)
		if len(conj) == 0 {
			conj = []string{"TRUE"}
		}
		parts = append(parts, "("+strings.Join(conj, " AND ")+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// branchPropConds renders [store.GraphBranch.Props] on the row aliased alias
// as it is today, whatever the read instant (DEC-TDEF3GD). The first condition
// requires that the row still exists. A row inside a gate is today's already.
func branchPropConds(b *sqlBuilder, alias string, props []store.PropPredicate) []string {
	if len(props) == 0 {
		return nil
	}
	row := alias
	if !b.live {
		row = storeutil.LiveRow(alias)
	}
	conds := []string{row + ".properties IS NOT NULL"}
	for _, p := range props {
		conds = append(conds, propCondOn(b, row, p))
	}
	return conds
}

// gateCond is [existsCond] for an ACL gate predicate on the candidate row
// alias. The gate reads today's edges by id, so the row's entity must still
// hold that id (see [storeutil.SameEntity]).
func gateCond(alias, body string, negate bool) string {
	return storeutil.SameEntity(alias) + " AND " + existsCond(body, negate)
}

// existsCond wraps an EXISTS body, negating it for an absence query.
func existsCond(body string, negate bool) string {
	if negate {
		return "NOT EXISTS (" + body + ")"
	}
	return "EXISTS (" + body + ")"
}

// propCond renders one property predicate as a jsonb comparison.
//
// This MUST agree with [propmatch.Decide] on every value shape, because
// the same predicate is answered by the naive backend on fs/mem — the
// backend-parity rule in AGENTS.md. Two shapes need explicit handling
// beyond a plain `->>` comparison:
//
//   - LISTS (multi-select). `->>` renders an array as its JSON text
//     (`["a", "b"]`), so a plain `= 'a'` would never match, while the
//     naive side matches if ANY element equals the target. Equality
//     therefore branches to the containment operator `?` for arrays.
//     Likewise an EMPTY array is empty to the naive side but renders as
//     the two-character string `[]`, which is neither NULL nor blank.
//   - ABSENT vs JSON null vs empty string. All three are the SAME
//     "empty" state; `->>` already collapses the first two to SQL NULL.
//
// The NOT-equal cases carry an explicit emptiness guard deliberately.
// SQL's three-valued logic drops a NULL row on its own (NULL <> 'x' is
// NULL, not true), but a present-but-empty value would otherwise
// satisfy the comparison and widen the filter to include unset rows —
// the asymmetry pinned by the conformance suite. COALESCE is needed on
// the `?` operator for the same reason: it yields NULL, not false, for
// a missing key.
func propCond(b *sqlBuilder, p store.PropPredicate) string {
	return propCondOn(b, "e", p)
}

// propCondOn is [propCond] against an arbitrary table alias, so the same
// predicate spelling serves both the candidate row (`e`) and a joined
// endpoint row in a traversal. Keeping ONE spelling is what makes an
// endpoint filter reach the derived index: those indexes are PARTIAL on
// `jsonb_typeof(properties->'k') = 'string'`, and PostgreSQL matches a
// partial index only when the query implies its predicate — so a
// hand-rolled `->>` comparison next to this one would be correct and
// silently unindexed (TKT-RELTRV).
func propCondOn(b *sqlBuilder, alias string, p store.PropPredicate) string {
	if p.Op == store.PropNotEqualOrEmpty && p.Value == "" {
		// The Lua `~=` reading: not this value, OR not set at all. An empty
		// Value makes this degenerate (everything matches); rendering it as
		// TRUE keeps the SQL honest rather than silently meaning something
		// narrower. Decided before the property is bound: an unreferenced
		// placeholder makes PostgreSQL reject the statement (42P18).
		return "TRUE"
	}
	propArg := b.arg(p.Property)
	if p.Op == store.PropKeyEqual {
		return keyEqualCond(b, alias, propArg, p)
	}
	txt := fmt.Sprintf("(%s.properties ->> %s)", alias, propArg)
	jsn := fmt.Sprintf("(%s.properties -> %s)", alias, propArg)
	if p.Scalar && p.Op == store.PropEqual && p.Value != "" {
		valArg := b.arg(p.Value)
		return fmt.Sprintf("(jsonb_typeof(%s) = 'string' AND %s = %s)", jsn, txt, valArg)
	}
	if p.Scalar && p.Op == store.PropNotEqualOrEmpty {
		// The negation of the arm above. COALESCE because jsonb_typeof of
		// an absent key is NULL, and NOT NULL would drop the unset row.
		valArg := b.arg(p.Value)
		return fmt.Sprintf("(NOT COALESCE(jsonb_typeof(%s) = 'string' AND %s = %s, FALSE))", jsn, txt, valArg)
	}

	isEmpty := emptyCond(txt, jsn)

	switch p.Op {
	case store.PropEqual:
		if p.Value == "" {
			return isEmpty
		}
		return equalsCond(b, txt, jsn, p.Value)
	case store.PropNotEqual:
		if p.Value == "" {
			return "NOT " + isEmpty
		}
		return fmt.Sprintf("(NOT %s AND NOT %s)", isEmpty, equalsCond(b, txt, jsn, p.Value))
	case store.PropNotEqualOrEmpty:
		return fmt.Sprintf("(%s OR NOT %s)", isEmpty, equalsCond(b, txt, jsn, p.Value))
	case store.PropEqualOrEmpty:
		if p.Scalar {
			return fmt.Sprintf("(%s OR (jsonb_typeof(%s) = 'string' AND %s = %s))", isEmpty, jsn, txt, b.arg(p.Value))
		}
		return fmt.Sprintf("(%s OR %s)", isEmpty, equalsCond(b, txt, jsn, p.Value))
	case store.PropGreaterEqual, store.PropLessEqual, store.PropGreater, store.PropLess:
		switch p.Kind {
		case store.OrderText:
			return orderedCond(b, txt, jsn, p.Op, p.Value)
		case store.OrderString:
			return fmt.Sprintf(`(jsonb_typeof(%s) = 'string' AND %s COLLATE "C" %s %s)`,
				jsn, txt, orderedSQLOp(p.Op), b.arg(p.Value))
		case store.OrderInteger:
			n, err := strconv.ParseInt(p.Value, 10, 64)
			if err != nil {
				return b.fail(store.ValidatePropPredicates([]store.PropPredicate{p}))
			}
			return fmt.Sprintf("(%s %s %s)", integerExpr(txt, jsn), orderedSQLOp(p.Op), b.arg(n))
		case store.OrderDate:
			if !store.IsCalendarDate(p.Value) {
				return b.fail(store.ValidatePropPredicates([]store.PropPredicate{p}))
			}
			return fmt.Sprintf(`(%s AND %s COLLATE "C" %s %s)`, calendarDateCond(txt, jsn), txt, orderedSQLOp(p.Op), b.arg(p.Value))
		default:
			return b.fail(store.ValidatePropPredicates([]store.PropPredicate{p}))
		}
	case store.PropIsDate:
		// A literal pattern, C-collated so [0-9] is ASCII digits only.
		return fmt.Sprintf("(jsonb_typeof(%s) = 'string' AND (%s COLLATE \"C\") ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$')",
			jsn, txt)
	default:
		// PropKeyEqual returned above; anything else is unknown.
		return b.fail(store.UnknownPropOpError(p))
	}
}

// calendarDateCond is true when the property is a JSON string YYYY-MM-DD
// of ASCII digits naming a real day, as [store.IsCalendarDate] reads it.
// The casts sit in the THEN arms of nested CASEs: PostgreSQL does not
// promise the order of AND operands, and a cast must never run on text the
// shape check has not passed. Years follow the proleptic Gregorian
// calendar, as Go's time package does.
func calendarDateCond(txt, jsn string) string {
	y := fmt.Sprintf("substr(%s, 1, 4)::int", txt)
	m := fmt.Sprintf("substr(%s, 6, 2)", txt)
	d := fmt.Sprintf("substr(%s, 9, 2)::int", txt)
	days := fmt.Sprintf("(CASE %[1]s WHEN '02' THEN (CASE WHEN (%[2]s %% 4 = 0 AND %[2]s %% 100 <> 0) OR %[2]s %% 400 = 0"+
		" THEN 29 ELSE 28 END) WHEN '04' THEN 30 WHEN '06' THEN 30 WHEN '09' THEN 30 WHEN '11' THEN 30 ELSE 31 END)", m, y)
	return fmt.Sprintf("(CASE WHEN jsonb_typeof(%[1]s) = 'string' AND (%[2]s COLLATE \"C\") ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$'"+
		" THEN (CASE WHEN %[3]s::int BETWEEN 1 AND 12 THEN %[4]s BETWEEN 1 AND %[5]s ELSE FALSE END) ELSE FALSE END)",
		jsn, txt, m, d, days)
}

// emptyCond is true when the property whose text is txt and whose JSON is jsn
// is missing, JSON null, the empty string or the empty array. The derived
// empty-value index (createEmptyIndexDDL) is partial on this same expression,
// so the planner can serve the empty arm of a [store.PropEqualOrEmpty] from it.
func emptyCond(txt, jsn string) string {
	return fmt.Sprintf(
		"(%s IS NULL OR %s = '' OR (jsonb_typeof(%s) = 'array' AND jsonb_array_length(%s) = 0))",
		txt, txt, jsn, jsn)
}

// keyEqualCond renders [store.PropKeyEqual]: the entry Key of an object
// property is the string Value. The expressions spell exactly what the
// derived external-ref index (createExternalRefIndex) indexes, so the
// planner can use it. jsonb_typeof is 'string' only on an object entry that
// is a JSON string; on a non-object property `->` yields NULL.
func keyEqualCond(b *sqlBuilder, alias, propArg string, p store.PropPredicate) string {
	keyArg := b.arg(p.Key)
	entry := fmt.Sprintf("(%s.properties -> %s -> %s)", alias, propArg, keyArg)
	txt := fmt.Sprintf("(%s.properties -> %s ->> %s)", alias, propArg, keyArg)
	return fmt.Sprintf("(jsonb_typeof(%s) = 'string' AND %s = %s)", entry, txt, b.arg(p.Value))
}

// orderedCond renders [store.PropGreaterEqual] / [store.PropLessEqual] as
// a byte-wise text comparison, matching graphquerynaive's matchesOrdered.
// COLLATE "C" is what makes it byte-wise: under the database's default
// collation `'Zed' >= 'alpha'` is true, and in Go it is false.
//
// The jsonb_typeof guard is load-bearing, not defensive. `->>` renders an
// array as its JSON text (`["a", "b"]`) where Go's fmt.Sprint gives
// `[a b]`, so without the guard a range predicate over a list property
// would return different rows per backend. Excluding the shape is the one
// answer both can give. A missing key yields SQL NULL, so the comparison
// is already not-true for an absent property with no extra guard.
func orderedCond(b *sqlBuilder, txt, jsn string, op store.PropOp, value string) string {
	return fmt.Sprintf(`(jsonb_typeof(%s) <> 'array' AND %s <> '' AND %s COLLATE "C" %s %s)`,
		jsn, txt, txt, orderedSQLOp(op), b.arg(value))
}

// orderedSQLOp is the SQL operator of an ordered [store.PropOp]. Callers
// pass only the four ordered operators.
func orderedSQLOp(op store.PropOp) string {
	switch op {
	case store.PropLess:
		return "<"
	case store.PropLessEqual:
		return "<="
	case store.PropGreater:
		return ">"
	default:
		return ">="
	}
}

// integerExpr is the stored integer of a property as a numeric, or NULL
// when the value holds none: [store.OrderInteger], which must agree with
// propmatch.Integer on the row pgstore decodes. normalizeJSONNumbers decodes
// a JSON number as an int when its text is an int64 literal, else as the
// nearest float64, so the number arm follows the same two steps:
//
//   - text that is an optional minus and digits, in int64 range: that
//     integer, exactly;
//   - otherwise the nearest float8 (the float64 Go decodes), when it is
//     integral and in [-2^63, 2^63). It is converted through int8, which is
//     exact for such a value; a cast through numeric would round it. A
//     value at most 2^-1075 is 0, as Go rounds it. The cast to float8 runs
//     only when the magnitude is in [1, 1e19), so it cannot overflow or
//     underflow; any other value under 1 is never integral.
//
// A JSON string holds an integer when strconv.ParseInt accepts it: an
// optional sign, then digits, in int64 range. ParseInt takes any number of
// leading zeros, so they are stripped before the cast, and a string with
// more than 19 other digits is out of range before it reaches the cast.
// numeric cannot read a string of more than 131072 digits (issue 2427).
//
// Every guard sits in its own nested CASE. PostgreSQL does not promise the
// order of AND operands, and a cast must never run on a value it cannot
// read: the error would depend on a row the read gate may later hide.
func integerExpr(txt, jsn string) string {
	const lo, hi = "-9223372036854775808", "9223372036854775807"
	digits := fmt.Sprintf(`regexp_replace(%s, '^([+-]?)0*([0-9]{1,19})$', E'\\1\\2')`, txt)
	return fmt.Sprintf("(CASE jsonb_typeof(%[2]s)"+
		" WHEN 'number' THEN (CASE WHEN %[1]s ~ '^-?[0-9]+$'"+
		" THEN (CASE WHEN %[1]s::numeric BETWEEN %[3]s AND %[4]s THEN %[1]s::numeric END)"+
		" ELSE (CASE WHEN abs(%[1]s::numeric) <= 2.4703282292062327208828439643411068618252990130716238221279284125e-324 THEN 0"+
		" WHEN abs(%[1]s::numeric) >= 1 AND abs(%[1]s::numeric) < 1e19"+
		" THEN (CASE WHEN %[1]s::float8 = trunc(%[1]s::float8)"+
		" AND %[1]s::float8 >= '-9223372036854775808'::float8 AND %[1]s::float8 < '9223372036854775808'::float8"+
		" THEN %[1]s::float8::int8::numeric END) END) END)"+
		" WHEN 'string' THEN (CASE WHEN %[1]s ~ '^[+-]?0*[0-9]{1,19}$'"+
		" THEN (CASE WHEN %[5]s::numeric BETWEEN %[3]s AND %[4]s THEN %[5]s::numeric END) END)"+
		" END)", txt, jsn, lo, hi, digits)
}

// equalsCond renders value equality, matching [propmatch] semantics: a
// scalar compares by its text form, an array matches when ANY element
// equals the target (multi-select). COALESCE keeps the containment test
// false rather than NULL when the key is absent, so a surrounding NOT
// behaves.
func equalsCond(b *sqlBuilder, txt, jsn, value string) string {
	valArg := b.arg(value)
	return fmt.Sprintf(
		"(CASE WHEN jsonb_typeof(%s) = 'array' THEN COALESCE(%s ? %s, false) ELSE %s = %s END)",
		jsn, jsn, valArg, txt, valArg)
}

// buildGraphQuerySQL emits the SQL + args list for a GraphQuery. When
// countOnly is true the outer SELECT becomes `SELECT count(*)`
// instead of streaming entity columns. The function is exported via
// package-private tests so the CTE shape can be pinned without
// running against a live database.
//
// The query is built up in pieces so each optional predicate / CTE
// appears only when it can contribute. This keeps query plans honest:
// PostgreSQL's planner won't optimize away a CTE that's "always
// trivial", so collapsing them in Go saves real work.
//
// **SQL injection safety.** Every caller-supplied value
// (q.EntityType, RelationPredicate.Endpoints / OfTypes /
// InheritThrough / EntityInheritThrough, Depth, EntityDepth, and the
// MatchingFaces candidate id slice) flows through [sqlBuilder.arg],
// which returns a positional placeholder (`$N`) and appends the
// value to args. The Sprintf calls in this file substitute only:
//
//   - those placeholder strings (already `$N`-formatted by arg)
//   - compile-time string literals (CTE names like
//     `in_endpoint_closure`, column names like `r.from_id`)
//   - the `prefix` argument to buildPredicateSQL, which is an
//     in-package constant (`"in"`, `"out"`) or one built from such a
//     constant and an integer index ([relatedPrefix], the `Any` and
//     visibility prefixes)
//
// User data never reaches the SQL text. The same property holds
// when BuildGraphQuerySQLForTest is invoked from tests — the
// builder treats all input the same way.
func buildGraphQuerySQL(q store.GraphQuery, countOnly bool) (sqlText string, args []any, err error) {
	if countOnly {
		return buildGraphQuerySQLSelect(q, graphSelectCount)
	}
	return buildGraphQuerySQLSelect(q, graphSelectRows)
}

// graphSelect chooses what a graph query projects: whole rows, content-free
// header rows, or a count. The predicate evaluation is identical across the
// three — only the SELECT list and ordering differ.
type graphSelect int

const (
	graphSelectRows graphSelect = iota
	graphSelectHeaders
	graphSelectCount
)

// graphSelectLists are the column lists for the row projections; scanEntity
// and scanEntityHeader expect exactly these columns in this order.
var graphSelectLists = map[graphSelect]string{
	graphSelectRows:    "e.id, e.type, e.face, e.properties, e.content, e.updated_at",
	graphSelectHeaders: "e.id, e.type, e.face, e.properties, e.updated_at",
}

func buildGraphQuerySQLSelect(q store.GraphQuery, sel graphSelect) (sqlText string, args []any, err error) {
	return buildGraphQueryPageSQL(q, sel, nil)
}

// buildGraphQueryPageSQL is [buildGraphQuerySQLSelect] resuming after the row
// after when it is non-nil. The condition joins the candidate WHERE. In a
// world it compares the id alone, inside the DISTINCT ON: it removes whole id
// families, so it can never leave a family partly visible to the rank. Under
// AllFaces and AtFaces an id has several rows and a page can end inside its
// family, so the condition compares (id, face), the result order. It also
// narrows the seed of each candidate-rooted closure (see sqlBuilder.pageAfter).
// The caller appends the page LIMIT, so q must set no Limit or Offset of its
// own.
//
// An unknown property operator is [store.ErrInvalidQuery].
func buildGraphQueryPageSQL(
	q store.GraphQuery, sel graphSelect, after *entity.Ref,
) (sqlText string, args []any, err error) {
	b := &sqlBuilder{}
	// $1 is always q.EntityType.
	typeArg := b.arg(q.EntityType)

	var idAfter string
	if after != nil {
		b.pageAfter = b.arg(after.ID)
		if _, inWorld := q.Faces.World(); inWorld {
			b.pageSeedOp = ">"
			idAfter = "e.id > " + b.pageAfter
		} else {
			// The resumed family may still have faces to serve, so its
			// closure seed stays.
			b.pageSeedOp = ">="
			idAfter = "(e.id, e.face) > (" + b.pageAfter + ", " + b.arg(after.Face.String()) + ")"
		}
	}

	// World-scoped RESULT rows (TKT-WAV8XP PR-C). Relation predicates
	// and their recursive CTEs stay un-worlded on purpose (Q5): identity
	// structure must not depend on the reader's world.
	with, source := graphSource(b, q, typeArg, idAfter)
	if b.err != nil {
		return "", nil, b.err
	}
	if sel == graphSelectCount {
		// count(*) counts the rows graphSource yields: one per id under
		// InWorld, one per selected face under AllFaces and AtFaces.
		return withClause(with) + "SELECT count(*) FROM " + source, b.args, nil
	}

	var sb strings.Builder
	sb.WriteString(withClause(with))
	sb.WriteString("SELECT " + graphSelectLists[sel] + " FROM " + source)
	// Ordering and paging (TKT-1U8XYN). The sort is byte-wise on the
	// property's text form (COLLATE "C" — the Go comparator's semantics)
	// with PostgreSQL's default null placement, which treats an absent value
	// as the largest: last ascending, first descending. That default is
	// deliberate — it is what lets one expression index serve both
	// directions (a backward scan of an ASC index is exactly DESC NULLS
	// FIRST) — and the Go comparators mirror it. The id tiebreak keeps the
	// order total, and is the whole order when q names none.
	sb.WriteString(" ORDER BY ")
	for _, spec := range q.OrderBy {
		sb.WriteString(orderKeySQL(b, spec) + ", ")
	}
	sb.WriteString("e.id ASC")
	if _, inWorld := q.Faces.World(); !inWorld {
		// AllFaces and AtFaces return several rows per id; the face
		// tiebreak keeps their order total, as graphquerynaive's is.
		sb.WriteString(", e.face ASC")
	}
	if q.Limit > 0 {
		sb.WriteString(" LIMIT " + b.arg(q.Limit))
	}
	if q.Offset > 0 {
		sb.WriteString(" OFFSET " + b.arg(q.Offset))
	}
	return sb.String(), b.args, nil
}

// orderKeySQL renders one sort key: a byte-wise text comparison, or a rank
// over the declared value order when the spec carries one.
//
// # Why the values are literals and not bind parameters
//
// The rank has to match the expression index the reconciler derives
// (createListIndexDDL), and PostgreSQL matches an expression index by
// expression EQUIVALENCE. A `CASE` whose arms are `$2, $3, …` is not the same
// expression as one whose arms are literals, so the index stops being used —
// not immediately, which is what makes it dangerous, but once the plan cache
// switches from a custom to a generic plan after five executions of a prepared
// statement. Measured on 200k rows: 4 buffers with literals, 1,915 with bind
// parameters, both from the same statement (TKT-9OFGH4).
//
// The values come from operator-authored schema.yaml, the same trust level the
// derived-index DDL already interpolates, and they go through quoteLiteral so
// an embedded quote cannot break the statement. Do NOT "fix" this back to
// b.arg: it reads safer and silently costs the index.
func orderKeySQL(b *sqlBuilder, spec store.OrderSpec) string {
	dir := " ASC"
	if spec.Descending {
		dir = " DESC"
	}
	if len(spec.Values) == 0 {
		// No rank, so no expression index to match: the property name stays a
		// bind parameter, as it has always been.
		return "(e.properties ->> " + b.arg(spec.Property) + `) COLLATE "C"` + dir
	}
	// Ranked keys interpolate the PROPERTY NAME as well as the values.
	// Measured: with the name bound as $n and everything else identical, a
	// generic plan seq-scans (1,915 buffers) because `properties ->> $n` is
	// not the same expression as `properties->>'status'`; with it literal the
	// same query is an Index Scan at 4 buffers. Property names come from the
	// metamodel, and quoteLiteral escapes them regardless.
	name := quoteLiteral(spec.Property)
	text := "((properties->>" + name + `) COLLATE "C")` + dir
	var sb strings.Builder
	sb.WriteString("(CASE (properties->>" + name + ")")
	for i, v := range spec.Values {
		sb.WriteString(" WHEN " + quoteLiteral(v) + " THEN " + strconv.Itoa(i))
	}
	// Every undeclared value shares one rank past the end, so they sort after
	// the declared ones; the text key then orders them among themselves,
	// matching compareOrderValues on the Go path.
	//
	// The direction applies to BOTH keys. Ranking ascending while the tiebreak
	// descends would order the enum forwards and its unranked values
	// backwards, which no caller asked for.
	sb.WriteString(" ELSE " + strconv.Itoa(len(spec.Values)) + " END)" + dir)
	return sb.String() + ", " + text
}

// buildPredicateSQL emits (CTE definitions, EXISTS clause) for one
// HasInbound / HasOutbound predicate. The CTE name uses prefix so
// in/out predicates don't collide when both are set.
//
// The endpoint and entity expansions are independent: each emits its
// own CTE only when Predicate.InheritThrough / EntityInheritThrough
// is non-empty AND the corresponding Depth is > 0. When omitted, the
// EXISTS query references the seed directly. Both closures follow
// identity-scoped edges only (a "" tail): content-scoped edges confer no
// inheritance (stage-2 ruling D5).
//
// sel is the selection an EndpointMatch inherits when it sets none.
func buildPredicateSQL(
	b *sqlBuilder, prefix string,
	p store.RelationPredicate, typeArg string, dir store.Direction, sel store.FaceSelection,
) (with []string, exists string) {
	// The endpoints arg is registered LAZILY: with no endpoints named
	// ("any endpoint") nothing references it, and an unreferenced
	// placeholder makes PostgreSQL reject the statement with "could not
	// determine data type of parameter" (42P18).
	var endpointsArg string
	if len(p.Endpoints) > 0 {
		endpointsArg = b.arg(p.Endpoints)
	}

	// endpointSrc: SQL expression yielding the set of endpoint IDs
	// the EXISTS clause matches against. Without InheritThrough this
	// is just the unnested input; with it, a recursive CTE.
	var endpointSrc string
	if endpointsArg != "" {
		endpointSrc = fmt.Sprintf(`SELECT unnest(%s::text[]) COLLATE "C"`, endpointsArg)
	}
	if len(p.Endpoints) > 0 && len(p.InheritThrough) > 0 && p.Depth > 0 {
		throughArg := b.arg(p.InheritThrough)
		depthArg := b.arg(cappedDepth(p.Depth))
		cteName := prefix + "_endpoint_closure"
		with = append(with, fmt.Sprintf(`%s(id, depth) AS (
    SELECT unnest(%s::text[]) COLLATE "C", 0
    UNION
    SELECT r.to_id, c.depth + 1
    FROM %s r
    JOIN %s c ON r.from_id = c.id
    WHERE r.from_face = '' AND r.rel_type = ANY(%s)
      AND c.depth < %s
)`, cteName, endpointsArg, b.relationsTable(), cteName, throughArg, depthArg))
		endpointSrc = "SELECT id FROM " + cteName
	}

	entityJoin := "e.id"
	if cte, join := entityClosureSQL(b, prefix, p, typeArg); cte != "" {
		with = append(with, cte)
		entityJoin = join
	}

	// Direction picks which side of the relation matches the endpoint.
	endpointCol, entityCol := "r.from_id", "r.to_id"
	if dir == store.DirectionOutgoing {
		endpointCol, entityCol = "r.to_id", "r.from_id"
	}

	// Build the EXISTS body. OfTypes is optional: when omitted, all
	// relation types match (consistent with naive impl's behavior).
	//
	// An EndpointMatch adds an INNER JOIN onto the endpoint row, which is
	// also what gives a dangling edge the naive backend's answer (no row, no
	// match) without a separate existence test.
	epSel := endpointSelection(p.EndpointMatch, sel)
	var existsSB strings.Builder
	existsSB.WriteString("SELECT 1 FROM " + b.relationsTable() + " r ")
	if p.EndpointMatch != nil {
		fmt.Fprintf(&existsSB, "JOIN %s %s ON %s.id = %s ", b.entitiesTable(), prefix+"_ep", prefix+"_ep", endpointCol)
	}
	existsSB.WriteString("WHERE ")
	if p.EndpointMatch != nil {
		existsSB.WriteString(endpointHopCond(b, prefix+"_ep", p.EndpointMatch, epSel))
	}
	if len(p.OfTypes) > 0 {
		typesArg := b.arg(p.OfTypes)
		fmt.Fprintf(&existsSB, "r.rel_type = ANY(%s) AND ", typesArg)
	}
	// An empty Endpoints list means "any endpoint" — the predicate is
	// then purely about the edge existing, which is what an absence
	// query ("has no implements edge at all") needs. Emitting the
	// endpoint constraint against an empty array would match nothing and
	// make every negated any-endpoint query match everything.
	if len(p.Endpoints) > 0 {
		fmt.Fprintf(&existsSB, "%s IN (%s) AND ", endpointCol, endpointSrc)
	}
	fmt.Fprintf(&existsSB, "%s IN (%s)", entityCol, entityJoin)
	// The edge's own properties, on the edge row this EXISTS names. The
	// closure CTEs walk their own `relations r` and never see these.
	for _, pp := range p.EdgeProps {
		existsSB.WriteString(" AND " + propCondOn(b, "r", pp))
	}

	if m := p.EndpointMatch; m != nil {
		alias := prefix + "_ep"
		if m.EntityType != "" {
			fmt.Fprintf(&existsSB, " AND %s.type = %s", alias, b.arg(m.EntityType))
		}
		for _, pp := range m.Props {
			existsSB.WriteString(" AND " + propCondOn(b, alias, pp))
		}
		// A chained hop recurses with the endpoint as the new candidate row.
		// The nested call emits its own `e`-relative entityJoin, so the alias
		// is rewritten to this endpoint — see nestedPredicateSQL.
		for _, chain := range []struct {
			pred *store.RelationPredicate
			dir  store.Direction
		}{
			{m.HasInbound, store.DirectionIncoming},
			{m.HasOutbound, store.DirectionOutgoing},
		} {
			if chain.pred == nil {
				continue
			}
			w, ex := nestedPredicateSQL(b, alias, *chain.pred, alias, chain.dir, epSel)
			with = append(with, w...)
			existsSB.WriteString(" AND " + existsCond(ex, chain.pred.Negate))
		}
	}

	return with, existsSB.String()
}

// buildGatePredicateSQL is [buildPredicateSQL] for an ACL read gate: a
// HasInbound / HasOutbound predicate or an Any branch, never a Related
// traversal. Its edges and endpoint rows read the live tables under a read
// instant, so the past is read with today's ACL (DEC-TDEF3GD; see instant.go).
func buildGatePredicateSQL(
	b *sqlBuilder, prefix string,
	p store.RelationPredicate, typeArg string, dir store.Direction, sel store.FaceSelection,
) (with []string, exists string) {
	prev := b.live
	b.live = true
	defer func() { b.live = prev }()
	return buildPredicateSQL(b, prefix, p, typeArg, dir, sel)
}

// entityClosureSQL returns the candidate-entity expansion of p: a recursive
// CTE yielding (id, root) pairs and the expression the EXISTS clause joins
// the candidate through. Both are empty when p does not climb.
func entityClosureSQL(b *sqlBuilder, prefix string, p store.RelationPredicate, typeArg string) (cte, join string) {
	if len(p.EntityInheritThrough) > 0 && p.EntityDepth > 0 {
		entityThroughArg := b.arg(p.EntityInheritThrough)
		entityDepthArg := b.arg(cappedDepth(p.EntityDepth))
		cteName := prefix + "_entity_closure"
		var seedAfter string
		if b.pageAfter != "" {
			seedAfter = " AND e0.id " + b.pageSeedOp + " " + b.pageAfter
		}
		if b.closureSeed != "" {
			seedAfter += " AND e0.id IN (" + b.closureSeed + ")"
		}
		cte = fmt.Sprintf(`%s(id, root, depth) AS (
    -- IDENTITY ANCHOR (TKT-WAV8XP Q5). The seed is ENTITY-level: one row
    -- per id of the type, whatever faces it has, so a faced candidate
    -- inherits exactly as an unfaced one does. It stays UN-WORLDED on
    -- purpose: role/containment climbing is world-insensitive, so who an
    -- entity inherits from must not change with the reader's world.
    -- Shared between the graph-query and visible-search paths via
    -- buildPredicateSQL, so a world arm here would leak into search too.
    SELECT DISTINCT e0.id, e0.id, 0 FROM entities e0 WHERE e0.type = %s%s
    UNION
    SELECT r.to_id, c.root, c.depth + 1
    FROM %s r
    JOIN %s c ON r.from_id = c.id
    WHERE r.from_face = '' AND r.rel_type = ANY(%s)
      AND c.depth < %s
)`, cteName, typeArg, seedAfter, b.relationsTable(), cteName, entityThroughArg, entityDepthArg)
		join = fmt.Sprintf("(SELECT id FROM %s WHERE root = e.id)", cteName)
	}
	return cte, join
}

// endpointHopCond is the leading conjunct of an endpoint-match hop: the edge
// is identity-scoped, and the endpoint row is the one sel reads and m's gate
// admits. See
// [store.RelationPredicate.EndpointMatch].
func endpointHopCond(
	b *sqlBuilder, alias string, m *store.EndpointPredicate, sel store.FaceSelection,
) string {
	out := "r.from_face = '' AND "
	if c := endpointFaceCond(b, alias, m.Any, sel); c != "" {
		out += c + " AND "
	}
	if len(m.Any) > 0 {
		out += endpointAnySQL(b, alias, m.Any, sel) + " AND "
	}
	return out
}

// rivalGate renders what gate asks of rival, another face of an endpoint row
// that gate admits, or "" when it asks nothing more. The edges of a gate hold
// for the whole entity, so a gate of relations alone asks only that rival's id
// is still its own: that can differ per face under a read instant. Any other
// gate is rendered again, so each level of nested gates doubles the statement;
// the depth cap bounds that.
func rivalGate(b *sqlBuilder, rival string, gate []store.GraphBranch, sel store.FaceSelection) string {
	trims, free := false, len(gate) == 0
	for _, br := range gate {
		trims = trims || len(br.FaceIn) > 0 || len(br.Props) > 0
		free = free || br.HasInbound == nil && br.HasOutbound == nil
	}
	switch {
	case trims:
		return " AND " + endpointAnySQL(b, rival, gate, sel)
	case free || b.live:
		return ""
	}
	return " AND " + storeutil.SameEntity(rival)
}

// endpointFaceCond renders the face an endpoint alias is read at under sel,
// or "" when every face is read. Under a non-default world the endpoint row
// must be its family's prime: a candidate no better-ranked candidate of the
// same id beats. Candidates of one family never tie on rank (a chain lists
// each face once), so the strict comparison picks exactly one row.
//
// gate is the endpoint's read gate. It trims the faces before the rank, so a
// face it does not admit is no rival.
func endpointFaceCond(
	b *sqlBuilder, alias string, gate []store.GraphBranch, sel store.FaceSelection,
) string {
	w, ok := sel.World()
	if !ok || w.IsTrivial() {
		return faceSelectionCond(sel, alias, &b.args)
	}
	rival := alias + "_w"
	rank, cand := worldSQL(w, alias, &b.args)
	rivalRank, rivalCand := worldSQL(w, rival, &b.args)
	rivalCand += rivalGate(b, rival, gate, sel)
	return "(" + cand + " AND NOT EXISTS (SELECT 1 FROM " + b.entitiesTable() + " " + rival +
		" WHERE " + rival + ".id = " + alias + ".id AND " + rivalCand +
		" AND (" + rivalRank + ") < (" + rank + ")))"
}

// endpointSelection is the selection an endpoint match is evaluated at: its
// own when set, else the enclosing one.
func endpointSelection(m *store.EndpointPredicate, enclosing store.FaceSelection) store.FaceSelection {
	if m != nil && !m.Faces.IsZero() {
		return m.Faces
	}
	return enclosing
}

// nestedPredicateSQL is [buildPredicateSQL] for a hop whose CANDIDATE row is
// an endpoint alias rather than the outer `e`. It exists because
// buildPredicateSQL hardcodes `e.id` as the candidate side (correct for the
// top-level query, wrong one hop in), and because a nested hop must not
// re-anchor an EntityInheritThrough closure on the outer entity type.
//
// A nested hop supports type, properties and further chaining; it does NOT
// support the two inheritance expansions. Those are ACL constructs anchored on
// the query's own entity type (see the identity-anchor note in
// buildPredicateSQL), and silently re-anchoring them on an endpoint would
// change who inherits from whom.
//
// Both the nesting bound and the refusal of those fields are enforced UP
// FRONT by checkGraphQueryScope, so by the time this runs the predicate is
// known to be emittable. Ignoring them here — the original behavior — made
// this backend DIVERGE from graphquerynaive, which routes the same predicate
// back through matchesPredicate and DOES expand both closures.
func nestedPredicateSQL(
	b *sqlBuilder, prefix string, p store.RelationPredicate, candidateAlias string, dir store.Direction,
	sel store.FaceSelection,
) (with []string, exists string) {
	endpointCol, entityCol := "r.from_id", "r.to_id"
	if dir == store.DirectionOutgoing {
		endpointCol, entityCol = "r.to_id", "r.from_id"
	}

	epSel := endpointSelection(p.EndpointMatch, sel)
	var sb strings.Builder
	sb.WriteString("SELECT 1 FROM " + b.relationsTable() + " r ")
	alias := prefix + "_ep"
	if p.EndpointMatch != nil {
		fmt.Fprintf(&sb, "JOIN %s %s ON %s.id = %s ", b.entitiesTable(), alias, alias, endpointCol)
	}
	sb.WriteString("WHERE ")
	if p.EndpointMatch != nil {
		sb.WriteString(endpointHopCond(b, alias, p.EndpointMatch, epSel))
	}
	if len(p.OfTypes) > 0 {
		fmt.Fprintf(&sb, "r.rel_type = ANY(%s) AND ", b.arg(p.OfTypes))
	}
	if len(p.Endpoints) > 0 {
		fmt.Fprintf(&sb, "%s = ANY(%s::text[]) AND ", endpointCol, b.arg(p.Endpoints))
	}
	fmt.Fprintf(&sb, "%s = %s.id", entityCol, candidateAlias)
	for _, pp := range p.EdgeProps {
		sb.WriteString(" AND " + propCondOn(b, "r", pp))
	}

	if m := p.EndpointMatch; m != nil {
		if m.EntityType != "" {
			fmt.Fprintf(&sb, " AND %s.type = %s", alias, b.arg(m.EntityType))
		}
		for _, pp := range m.Props {
			sb.WriteString(" AND " + propCondOn(b, alias, pp))
		}
		for _, chain := range []struct {
			pred *store.RelationPredicate
			dir  store.Direction
		}{
			{m.HasInbound, store.DirectionIncoming},
			{m.HasOutbound, store.DirectionOutgoing},
		} {
			if chain.pred == nil {
				continue
			}
			w, ex := nestedPredicateSQL(b, alias, *chain.pred, alias, chain.dir, epSel)
			with = append(with, w...)
			sb.WriteString(" AND " + existsCond(ex, chain.pred.Negate))
		}
	}
	return with, sb.String()
}

// cappedDepth bounds depth at the naive impl's cap so the SQL and
// the Go impl agree on the recursion ceiling. Negative inputs are
// treated as 0 (no expansion); the conformance suite's Depth=0
// no-op case pins this.
func cappedDepth(d int) int {
	if d < 0 {
		return 0
	}
	if d > graphquerynaive.DepthCap {
		return graphquerynaive.DepthCap
	}
	return d
}

// sqlBuilder accumulates positional placeholders and their values.
// Each call to arg appends to args and returns the matching $N.
// Building queries this way (instead of fmt-substituting values into
// the string) keeps every value parameterised — never interpolated
// into SQL text, never a SQL-injection surface even when callers
// pass arbitrary strings.
// graphWorldScope returns the WHERE fragment scoping a graph query's
// RESULT rows to its selection, plus, under a non-default world, the
// DISTINCT ON / ORDER BY pieces the caller needs to pick one prime per
// family (TKT-WAV8XP PR-C). Under AllFaces and AtFaces every selected row is
// a result row, so no rank is returned.
//
// Scope applies to the entities the query RETURNS. Relation predicates
// and their CTEs walk the graph's IDENTITY structure and are deliberately
// NOT world-resolved (Q5): who an entity is related to, and what it
// inherits through a containment or role chain, must not depend on the
// reader's world. That is why the recursive CTE seeds are entity-level —
// see the annotation there.
//
// For the default world this is the historical `e.face = ”`, costing
// exactly what it did before worlds existed.
// It takes the whole query rather than just the WorldScope so the FaceIn
// filter cannot be applied at one call site and forgotten at another — all
// three graph paths go through here (TKT-O7R2A1).
func graphWorldScope(b *sqlBuilder, q store.GraphQuery) (where, distinctOn, rankOrder string) {
	faceIn := func(base string) string {
		if len(q.FaceIn) == 0 {
			return base
		}
		vals := make([]string, len(q.FaceIn))
		for i, f := range q.FaceIn {
			vals[i] = f.String()
		}
		// ANDed beside the candidate predicate and BEFORE the rank, so an
		// entity whose top-choice face is excluded falls through to the next
		// candidate rather than vanishing.
		return "(" + base + ") AND e.face = ANY(" + b.arg(vals) + ")"
	}
	sel := q.Faces.FlattenedWhenUnranked(q.EntityType)
	w, ok := sel.World()
	if !ok || w.IsTrivial() {
		base := faceSelectionCond(sel, "e", &b.args)
		if base == "" {
			base = "TRUE"
		}
		return faceIn(base), "", ""
	}
	// "e" is the alias the graph queries give the entities table.
	rank, candidate := worldSQL(w, "e", &b.args)
	return faceIn(candidate), "DISTINCT ON (e.id) ", " ORDER BY e.id ASC, (" + rank + ") ASC, e.face ASC"
}

type sqlBuilder struct {
	args []any
	// pageAfter is the placeholder of a keyset page's resume id, or "". A
	// candidate-rooted closure seeds only from ids pageSeedOp it: its rows
	// are joined on root = e.id, and no e on the page sorts before it, so the
	// skipped seeds could never match. Without this each page would re-walk
	// the closure of every entity of the type.
	pageAfter string
	// pageSeedOp is ">" when the page resumes after a whole family and ">="
	// when it may resume inside one.
	pageSeedOp string
	// closureSeed is a subquery of the only candidate ids the statement asks
	// about, or "". A candidate-rooted closure then seeds from those ids
	// alone, for the reason pageAfter does (T12). See [graphSourceSeeded].
	closureSeed string
	// err is the first predicate the builder could not render. A builder
	// that sees it set must not run the statement.
	err error
	// live is set while the builder renders an ACL gate predicate (see
	// [buildGatePredicateSQL]): its relation and endpoint reads name the
	// live tables, so a read instant does not move them into the past.
	live bool
}

// relationsTable is the relations table the predicate being rendered reads.
func (b *sqlBuilder) relationsTable() string {
	if b.live {
		return storeutil.LiveTable("relations")
	}
	return "relations"
}

// entitiesTable is the entities table the predicate being rendered reads
// for an endpoint row. The candidate rows and a closure's seed stay on
// `entities`: they enumerate the rows the query returns.
func (b *sqlBuilder) entitiesTable() string {
	if b.live {
		return storeutil.LiveTable("entities")
	}
	return "entities"
}

// fail records err, keeping the first, and renders a condition that holds
// for no row in case a caller builds on it anyway.
func (b *sqlBuilder) fail(err error) string {
	if b.err == nil {
		b.err = err
	}
	return "FALSE"
}

func (b *sqlBuilder) arg(v any) string {
	b.args = append(b.args, v)
	return fmt.Sprintf("$%d", len(b.args))
}

// relatedPrefix names the CTEs of the i-th [store.GraphQuery.Related] entry.
// Indexed so two entries, or an entry and HasInbound/HasOutbound, never
// share a CTE name.
func relatedPrefix(i int) string { return "rel" + strconv.Itoa(i) }

// relatedDirection maps a [store.DirectedRelation] onto the direction
// buildPredicateSQL reads its predicate in.
func relatedDirection(rel store.DirectedRelation) store.Direction {
	if rel.Incoming {
		return store.DirectionIncoming
	}
	return store.DirectionOutgoing
}
