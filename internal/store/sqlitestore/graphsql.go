package sqlitestore

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
	"github.com/Sourcehaven-BV/rela/internal/store/storeutil"
)

// This file renders a store.GraphQuery as one SQLite statement. It mirrors
// pgstore's graphquery.go function by function, under the same names, so a
// change to one builder has an obvious counterpart in the other. The two
// dialects differ in the leaves only:
//
//   - Placeholders are numbered (?N) and a list binds as ONE JSON array read
//     back through json_each, where pgstore binds a text[] and unnests it.
//   - JSON paths are SQL LITERALS, never bound, so a query expression is
//     textually the expression a derived index was built on. SQLite matches an
//     index expression structurally, and a bound path is a different
//     expression. See [jsonPath] for why that is safe.
//   - A property's text form is [txtExpr], because `->>` yields SQLite's own
//     types (1 for true, a REAL for 1.5) where pgstore's `->>` yields text.
//   - A world picks its prime with ROW_NUMBER, as the entity listings do,
//     because SQLite has no DISTINCT ON.
//
// Every value is bound. The only caller data rendered into the text is a
// property name inside a JSON path and a declared enum value inside an ORDER
// BY rank, both through [quoteLiteral] after [safeLiteral] admitted them. A
// name or value it refuses marks the builder unsafe, and the caller answers
// the WHOLE query through graphquerynaive. Refusing one arm instead would be
// unsound: inside a NOT, a skipped arm inverts.

// jsonPath renders the SQLite JSON path selecting the top-level key prop, as a
// SQL string literal: `'$."prop"'`.
//
// The key is double-quoted inside the path so `.`, `[` and spaces are part of
// the key rather than path syntax. A key containing `"` or `\` cannot be
// quoted that way, and a control character has no business in a property
// name, so those mark the builder unsafe and the query falls back.
func (b *sqlBuilder) jsonPath(prop string) string {
	if prop == "" || strings.ContainsAny(prop, `"\`) || !safeLiteral(prop) {
		b.unsafe = true
		return "'$'"
	}
	return quoteLiteral(`$."` + prop + `"`)
}

// jsonKeyPath is [jsonPath] one level deeper: the entry key of the object
// held by prop, `'$."prop"."key"'`. A [store.PropKeyEqual] Key is already
// restricted to [a-z0-9_]; it is checked again here because the path is
// rendered, not bound.
func (b *sqlBuilder) jsonKeyPath(prop, key string) string {
	if prop == "" || key == "" || strings.ContainsAny(prop+key, `"\`) || !safeLiteral(prop+key) {
		b.unsafe = true
		return "'$'"
	}
	return quoteLiteral(`$."` + prop + `"."` + key + `"`)
}

// literal renders v as a SQL string literal, or marks the builder unsafe.
func (b *sqlBuilder) literal(v string) string {
	if !safeLiteral(v) {
		b.unsafe = true
		return "''"
	}
	return quoteLiteral(v)
}

// safeLiteral reports whether s may be rendered with [quoteLiteral]: no
// control characters, so no NUL can end the statement early.
func safeLiteral(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// quoteLiteral renders s as a SQL string literal. Doubling the quote is the
// whole escaping rule in SQLite; there are no backslash escapes.
func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// jsonArg binds vals as ONE JSON array and returns its placeholder.
func (b *sqlBuilder) jsonArg(vals []string) string {
	raw, err := json.Marshal(vals)
	if err != nil {
		// A []string always marshals; keep the query honest if it ever did not.
		b.unsafe = true
		return "'[]'"
	}
	return b.arg(string(raw))
}

// jsonList is the subquery listing vals' elements, for `x IN (...)`.
func (b *sqlBuilder) jsonList(vals []string) string {
	return "SELECT value FROM json_each(" + b.jsonArg(vals) + ")"
}

// propsCol is the properties column of alias, or the bare column for DDL.
func propsCol(alias string) string {
	if alias == "" {
		return "properties"
	}
	return alias + ".properties"
}

// rawExpr is `->>`: SQLite's value for the key, NULL when absent or JSON null.
func rawExpr(alias, path string) string {
	return "(" + propsCol(alias) + " ->> " + path + ")"
}

// typeExpr is the key's JSON type name, NULL when absent.
func typeExpr(alias, path string) string {
	return "json_type(" + propsCol(alias) + ", " + path + ")"
}

// txtExpr is a property's TEXT form, matching propmatch.Stringify and the
// graphquerynaive sort key: a string as is, an integer in decimal, a boolean
// as `true`/`false`, NULL when absent or JSON null. `->>` alone would give 1
// for true. A real renders as its JSON token, which is what the stored
// document holds.
//
// One spelling for queries and index DDL alike: an ORDER BY reaches a derived
// list index only when its key is structurally the indexed expression.
func txtExpr(alias, path string) string {
	col := propsCol(alias)
	return "(CASE json_type(" + col + ", " + path + ")" +
		" WHEN 'true' THEN 'true' WHEN 'false' THEN 'false'" +
		" WHEN 'real' THEN (" + col + " -> " + path + ")" +
		" ELSE CAST(" + col + " ->> " + path + " AS TEXT) END)"
}

// scalarEqualCond is a scalar string equality. It is the shape a derived
// query index serves: the index is partial on the same json_type guard and
// keyed on the same `->>` expression.
func scalarEqualCond(alias, path, valArg string) string {
	return "(" + typeExpr(alias, path) + " = 'text' AND " + rawExpr(alias, path) + " = " + valArg + ")"
}

// propCond renders one property predicate against the candidate row.
func propCond(b *sqlBuilder, p store.PropPredicate) string {
	return propCondOn(b, "e", p)
}

// propCondOn renders p against alias. It must agree with graphquerynaive's
// matchesProps on every value shape, as pgstore's propCondOn must; see there
// for the reasoning behind each arm. isEmpty covers a missing key, JSON null,
// the empty string and the empty array, and is never NULL itself, so a NOT
// around it behaves.
func propCondOn(b *sqlBuilder, alias string, p store.PropPredicate) string {
	if p.Op == store.PropKeyEqual {
		// An object entry that is a JSON string equal to Value. On a
		// non-object property the nested path is absent, so json_type is
		// NULL and the row does not match.
		return scalarEqualCond(alias, b.jsonKeyPath(p.Property, p.Key), b.arg(p.Value))
	}
	path := b.jsonPath(p.Property)
	if p.Scalar && p.Op == store.PropEqual && p.Value != "" {
		return scalarEqualCond(alias, path, b.arg(p.Value))
	}
	if p.Scalar && p.Op == store.PropNotEqualOrEmpty && p.Value != "" {
		// The negation of the arm above. COALESCE because json_type of an
		// absent key is NULL, and NOT NULL would drop the unset row.
		return "(NOT COALESCE(" + scalarEqualCond(alias, path, b.arg(p.Value)) + ", 0))"
	}
	raw := rawExpr(alias, path)
	isEmpty := "(" + raw + " IS NULL OR " + raw + " = '' OR (" + typeExpr(alias, path) +
		" = 'array' AND json_array_length(" + propsCol(alias) + ", " + path + ") = 0))"

	switch p.Op {
	case store.PropEqual:
		if p.Value == "" {
			return isEmpty
		}
		return equalsCond(b, alias, path, p.Value)
	case store.PropNotEqual:
		if p.Value == "" {
			return "NOT " + isEmpty
		}
		return "(NOT " + isEmpty + " AND NOT " + equalsCond(b, alias, path, p.Value) + ")"
	case store.PropNotEqualOrEmpty:
		if p.Value == "" {
			return "1"
		}
		return "(" + isEmpty + " OR NOT " + equalsCond(b, alias, path, p.Value) + ")"
	case store.PropEqualOrEmpty:
		if p.Scalar {
			return "(" + isEmpty + " OR " + scalarEqualCond(alias, path, b.arg(p.Value)) + ")"
		}
		return "(" + isEmpty + " OR " + equalsCond(b, alias, path, p.Value) + ")"
	case store.PropGreaterEqual, store.PropLessEqual, store.PropGreater, store.PropLess:
		switch p.Kind {
		case store.OrderText:
			return orderedCond(b, alias, path, p.Op, p.Value)
		case store.OrderString:
			// SQLite's default collation is BINARY, which compares the
			// UTF-8 bytes as Go does.
			return "(" + typeExpr(alias, path) + " = 'text' AND " + rawExpr(alias, path) + " " +
				orderedSQLOp(p.Op) + " " + b.arg(p.Value) + ")"
		case store.OrderDate:
			return "(" + calendarDateCond(alias, path) + " AND " + raw + " " + orderedSQLOp(p.Op) + " " + b.arg(p.Value) + ")"
		default:
			// OrderInteger (and anything unknown) runs on graphquerynaive.
			// Reading an integer the way propmatch.Integer does needs a
			// text-to-int64 parse SQLite has no exact spelling for, and
			// sqlite performance does not drive the design (TKT-8HY05WB).
			b.unsafe = true
			return "0"
		}
	case store.PropIsDate:
		// GLOB is anchored and compares bytes, so this is the exact shape.
		return "(" + typeExpr(alias, path) + " = 'text' AND " + raw + " GLOB " + dateGlob + ")"
	default:
		// PropKeyEqual returned above; anything else is unknown. The
		// statement must not run: the store falls back to graphquerynaive,
		// which answers [store.ErrInvalidQuery].
		b.unsafe = true
		return "0"
	}
}

// dateGlob is the YYYY-MM-DD shape of ASCII digits.
const dateGlob = "'[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'"

// calendarDateCond is true when the property is a text YYYY-MM-DD naming a
// real day, as [store.IsCalendarDate] reads it. date() rolls an impossible
// day over (2026-02-30 is 2026-03-02), so `date(x) IS x` keeps real days.
func calendarDateCond(alias, path string) string {
	raw := rawExpr(alias, path)
	return "(" + typeExpr(alias, path) + " = 'text' AND " + raw + " GLOB " + dateGlob + " AND date(" + raw + ") IS " + raw + ")"
}

// orderedCond is a byte-wise range test on the text form. Lists never match,
// because Go and SQL render a list differently (see pgstore's orderedCond).
func orderedCond(b *sqlBuilder, alias, path string, op store.PropOp, value string) string {
	txt := txtExpr(alias, path)
	return "(" + typeExpr(alias, path) + " <> 'array' AND " + txt + " <> '' AND " +
		txt + " " + orderedSQLOp(op) + " " + b.arg(value) + ")"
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

// equalsCond is value equality: a scalar by its text form, a list when a
// STRING element equals the target, as pgstore's `?` operator decides it.
// The array arm is an EXISTS, which is never NULL; the scalar arm is NULL for
// an absent key, which every caller guards with isEmpty or a plain AND.
func equalsCond(b *sqlBuilder, alias, path, value string) string {
	valArg := b.arg(value)
	return "(CASE WHEN " + typeExpr(alias, path) + " = 'array' THEN EXISTS (SELECT 1 FROM json_each(" +
		propsCol(alias) + ", " + path + ") je WHERE je.type = 'text' AND je.value = " + valArg + ")" +
		" ELSE " + txtExpr(alias, path) + " = " + valArg + " END)"
}

// buildPredicatePartsPrefixed emits the CTE definitions and the conjuncts
// shared by every graph statement, in pgstore's two groups: pre trims the
// candidate faces before a world ranks them, post tests the prime
// (BUG-2SKLD3). seed selects the ids an entity-inheritance closure starts
// from. Every CTE name is prefixed, so several queries' predicates can
// share one statement (the row conditions and path steps of a roll-up), as
// pgstore's does; a lone query passes "".
func buildPredicatePartsPrefixed(
	b *sqlBuilder, prefix string, q store.GraphQuery, seed string,
) (with, pre, post []string) {
	if q.HasInbound != nil {
		w, ex := buildGatePredicateSQL(b, prefix+"in", *q.HasInbound, seed, store.DirectionIncoming, q.Faces)
		with = append(with, w...)
		pre = append(pre, gateCond("e", ex, q.HasInbound.Negate))
	}
	if q.HasOutbound != nil {
		w, ex := buildGatePredicateSQL(b, prefix+"out", *q.HasOutbound, seed, store.DirectionOutgoing, q.Faces)
		with = append(with, w...)
		pre = append(pre, gateCond("e", ex, q.HasOutbound.Negate))
	}
	for i, rel := range q.Related {
		dir := store.DirectionOutgoing
		if rel.Incoming {
			dir = store.DirectionIncoming
		}
		w, ex := buildPredicateSQL(b, prefix+"rel"+strconv.Itoa(i), rel.Pred, seed, dir, q.Faces)
		with = append(with, w...)
		pre = append(pre, existsCond(ex, rel.Pred.Negate))
	}
	if len(q.Any) > 0 {
		w, cond := buildAnySQL(b, prefix+"any", q.Any, seed, q.Faces)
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
		cb := condBuilder{b: b, prefix: prefix + "wh", seed: seed, sel: q.Faces}
		post = append(post, cb.render(*q.Where))
		with = append(with, cb.with...)
	}
	return with, pre, post
}

// condBuilder renders a [store.GraphQuery.Where] tree, as pgstore's does:
// with the post conjuncts, one CTE prefix per relation leaf, and the
// operand of every NOT wrapped in COALESCE(..., 0) so a NULL leaf over an
// absent key cannot drop a row the two-valued reading keeps. A malformed
// node marks the builder unsafe, so graphquerynaive answers the query and
// reports the [store.ErrInvalidQuery].
type condBuilder struct {
	b      *sqlBuilder
	prefix string
	seed   string
	sel    store.FaceSelection
	with   []string
	n      int
}

func (cb *condBuilder) render(c store.Cond) string {
	switch c.Op {
	case store.CondProp:
		return propCond(cb.b, c.Prop)
	case store.CondRelated:
		dir := store.DirectionOutgoing
		if c.Rel.Incoming {
			dir = store.DirectionIncoming
		}
		prefix := cb.prefix + strconv.Itoa(cb.n) + "_"
		cb.n++
		w, ex := buildPredicateSQL(cb.b, prefix, c.Rel.Pred, cb.seed, dir, cb.sel)
		cb.with = append(cb.with, w...)
		return existsCond(ex, c.Rel.Pred.Negate)
	case store.CondNot:
		if len(c.Args) != 1 {
			cb.b.unsafe = true
			return "0"
		}
		return "(NOT COALESCE(" + cb.render(c.Args[0]) + ", 0))"
	case store.CondAnd, store.CondOr:
		if len(c.Args) == 0 {
			if c.Op == store.CondAnd {
				return "1"
			}
			return "0"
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
		cb.b.unsafe = true
		return "0"
	}
}

// graphSource renders what follows `SELECT <list> FROM ` in every graph
// statement: the in-scope rows satisfying q, one per id, aliased e. See
// pgstore's graphSource. ids, when set, is a subquery of the only ids asked
// about; it restricts the candidates and the closure seeds alike, so a page's
// statement costs the page, not the type.
func graphSource(b *sqlBuilder, q store.GraphQuery, typeArg, ids string) (with []string, source string) {
	return graphSourcePrefixed(b, "", q, typeArg, ids)
}

// graphSourcePrefixed is [graphSource] with every CTE name prefixed, so
// several graph sources can share one statement (the path steps of a
// roll-up).
func graphSourcePrefixed(
	b *sqlBuilder, prefix string, q store.GraphQuery, typeArg, ids string,
) (with []string, source string) {
	if q.EntityType == "" {
		// graphquerynaive reads every type for an empty EntityType, which
		// `e.type = ''` would silently turn into no rows.
		b.unsafe = true
	}
	seed := "SELECT e0.id FROM entities e0 WHERE e0.type = " + typeArg
	if ids != "" {
		// Unary + as for the candidates below: the id list must drive.
		seed = "SELECT e0.id FROM entities e0 WHERE e0.id IN (" + ids + ") AND +e0.type = " + typeArg
	}
	with, pre, post := buildPredicatePartsPrefixed(b, prefix, q, seed)
	scope, rank := graphScope(b, q)
	where := []string{scope}
	if len(q.FaceIn) > 0 {
		faces := make([]string, len(q.FaceIn))
		for i, f := range q.FaceIn {
			faces[i] = f.String()
		}
		// Before the rank; see [store.GraphQuery.FaceIn].
		where = append(where, "e.face IN ("+b.jsonList(faces)+")")
	}
	if ids == "" {
		where = append(where, "e.type = "+typeArg)
	} else {
		// Unary + keeps e.type out of index selection. Without statistics the
		// planner rates type=? no worse than the id list and walks the whole
		// type; the id list is one page, so the primary key must drive.
		where = append(where, "e.id IN ("+ids+")", "+e.type = "+typeArg)
	}
	where = append(where, pre...)
	if rank == "" {
		where = append(where, post...)
		return with, "entities e WHERE " + strings.Join(where, " AND ")
	}
	source = "(SELECT e.*, ROW_NUMBER() OVER (PARTITION BY e.id ORDER BY (" + rank + "), e.face) AS rn" +
		" FROM entities e WHERE " + strings.Join(where, " AND ") + ") e WHERE " +
		strings.Join(append([]string{"e.rn = 1"}, post...), " AND ")
	return with, source
}

// graphScope returns the condition scoping a graph statement's RESULT rows to
// q's selection and, under a non-default world, the rank its window orders
// by. Under AllFaces and AtFaces no rank is returned and every selected row
// is a result row.
func graphScope(b *sqlBuilder, q store.GraphQuery) (scope, rank string) {
	sel := q.Faces.FlattenedWhenUnranked(q.EntityType)
	if w, ok := sel.World(); ok && !w.IsTrivial() {
		rank, scope = worldSQL(b, w, "e")
		return scope, rank
	}
	if scope = faceSelectionCond(b, sel, "e"); scope == "" {
		scope = "1"
	}
	return scope, ""
}

// endpointFaceCond renders the face an endpoint alias is read at under sel
// (see store.RelationPredicate.EndpointMatch), or "" when every face is read.
// Under a non-default world the endpoint row must be its family's prime: a
// candidate no better-ranked candidate of the same id beats. Candidates of
// one family never tie on rank (a chain lists each face once), so the strict
// comparison picks exactly one row.
//
// gate is the endpoint's read gate. It trims the faces before the rank, so a
// face it does not admit is no rival.
func endpointFaceCond(
	b *sqlBuilder, alias string, gate []store.GraphBranch, sel store.FaceSelection,
) string {
	w, ok := sel.World()
	if !ok || w.IsTrivial() {
		return faceSelectionCond(b, sel, alias)
	}
	rival := alias + "_w"
	rank, cand := worldSQL(b, w, alias)
	rivalRank, rivalCand := worldSQL(b, w, rival)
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

// withClause renders the recursive CTE prefix, or nothing.
func withClause(with []string) string {
	if len(with) == 0 {
		return ""
	}
	return "WITH RECURSIVE " + strings.Join(with, ",\n") + "\n"
}

// buildNarrowingSQL renders [store.GraphQuery.Narrowing] as one conjunct, a
// disjunction of per-branch conjunctions, separate from Any's (see pgstore).
func buildNarrowingSQL(b *sqlBuilder, branches []store.NarrowBranch) string {
	parts := make([]string, 0, len(branches))
	for _, br := range branches {
		if len(br.Props) == 0 {
			parts = append(parts, "1")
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

// buildAnySQL renders [store.GraphQuery.Any] as one conjunct: a disjunction
// of per-branch `(EXISTS(relation) AND face IN faces)` arms, which trims the
// candidates before a world ranks them.
func buildAnySQL(
	b *sqlBuilder, prefix string, branches []store.GraphBranch, seed string, sel store.FaceSelection,
) (with []string, cond string) {
	cond = branchesCond(b, "e", branches, func(i int, p store.RelationPredicate, dir store.Direction) string {
		side := "in"
		if dir == store.DirectionOutgoing {
			side = "out"
		}
		w, ex := buildGatePredicateSQL(b, fmt.Sprintf("%s%d_%s", prefix, i, side), p, seed, dir, sel)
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
		_, ex := nestedPredicateSQL(b, alias, p, dir, sel)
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
			conj = append(conj, alias+".face IN ("+b.jsonList(vals)+")")
		}
		conj = append(conj, branchPropConds(b, alias, br.Props)...)
		if len(conj) == 0 {
			conj = []string{"1"}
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

// graphSelect chooses what a graph statement projects.
type graphSelect int

const (
	graphSelectRows graphSelect = iota
	graphSelectHeaders
	graphSelectCount
)

// graphSelectLists are the projections; scanEntity and scanEntityHeader expect
// exactly these columns in this order.
var graphSelectLists = map[graphSelect]string{
	graphSelectRows:    "e.id, e.type, e.face, e.properties, e.content, e.updated_at",
	graphSelectHeaders: "e.id, e.type, e.face, e.properties, e.updated_at",
}

// buildGraphQuerySQL renders q projected by sel. ok is false when a name could
// not be rendered safely and the query must go to graphquerynaive instead.
func buildGraphQuerySQL(q store.GraphQuery, sel graphSelect) (sqlText string, args []any, ok bool) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	with, source := graphSource(b, q, typeArg, "")
	if sel == graphSelectCount {
		return withClause(with) + "SELECT count(*) FROM " + source, b.args, !b.unsafe
	}

	var sb strings.Builder
	sb.WriteString(withClause(with))
	sb.WriteString("SELECT " + graphSelectLists[sel] + " FROM " + source)
	sb.WriteString(" ORDER BY ")
	for _, spec := range q.OrderBy {
		sb.WriteString(orderKeySQL(b, "e", spec) + ", ")
	}
	sb.WriteString("e.id ASC")
	if _, inWorld := q.Faces.World(); !inWorld {
		// AllFaces and AtFaces return several rows per id; the face
		// tiebreak keeps their order total, as graphquerynaive's is.
		sb.WriteString(", e.face ASC")
	}
	switch {
	case q.Limit > 0:
		sb.WriteString(" LIMIT " + b.arg(q.Limit))
	case q.Offset > 0:
		// SQLite has no OFFSET without LIMIT; a negative limit means none.
		sb.WriteString(" LIMIT -1")
	}
	if q.Offset > 0 {
		sb.WriteString(" OFFSET " + b.arg(q.Offset))
	}
	return sb.String(), b.args, !b.unsafe
}

// orderKeySQL renders one sort key as `(key IS NULL), [rank,] key`, all in
// the spec's direction. SQLite sorts NULL first ascending; the leading test
// puts an absent value last ascending and first descending, as pgstore and
// graphquerynaive do. The default BINARY collation is Go's byte order.
//
// alias is "e" in a query and "" in index DDL, and nothing else differs, so
// the two stay structurally equal.
func orderKeySQL(b *sqlBuilder, alias string, spec store.OrderSpec) string {
	dir := " ASC"
	if spec.Descending {
		dir = " DESC"
	}
	key := txtExpr(alias, b.jsonPath(spec.Property))
	out := "(" + key + " IS NULL)" + dir
	if rank := orderRankSQL(b, key, spec.Values); rank != "" {
		out += ", " + rank + dir
	}
	return out + ", " + key + dir
}

// orderRankSQL ranks key by its position in values, every undeclared value
// sharing one rank past the end. Values are literals for the reason pgstore's
// orderKeySQL gives: a bound CASE arm is a different expression from the
// indexed one.
func orderRankSQL(b *sqlBuilder, key string, values []string) string {
	if len(values) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("(CASE " + key)
	for i, v := range values {
		sb.WriteString(" WHEN " + b.literal(v) + " THEN " + strconv.Itoa(i))
	}
	sb.WriteString(" ELSE " + strconv.Itoa(len(values)) + " END)")
	return sb.String()
}

// buildGraphTotalSQL counts the in-scope entities of the type: GraphCount's
// denominator, world-scoped for the reason pgstore's is (RR-EHER1V).
func buildGraphTotalSQL(q store.GraphQuery) (sqlText string, args []any) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	scope, rank := graphScope(b, q)
	agg := "count(*)"
	if rank != "" {
		agg = "count(DISTINCT e.id)"
	}
	if len(q.FaceIn) > 0 {
		faces := make([]string, len(q.FaceIn))
		for i, f := range q.FaceIn {
			faces[i] = f.String()
		}
		scope += " AND e.face IN (" + b.jsonList(faces) + ")"
	}
	return "SELECT " + agg + " FROM entities e WHERE e.type = " + typeArg + " AND " + scope, b.args
}

// buildMatchingFacesSQL is the graph statement restricted to ids, selecting
// only the id and face.
func buildMatchingFacesSQL(q store.GraphQuery, ids []string) (sqlText string, args []any, ok bool) {
	b := &sqlBuilder{}
	typeArg := b.arg(q.EntityType)
	with, source := graphSource(b, q, typeArg, b.jsonList(ids))
	return withClause(with) + "SELECT e.id, e.face FROM " + source, b.args, !b.unsafe
}

// buildMatchingFacesBatchSQL renders the statement of
// [Store.MatchingFacesBatch] over the probes with ids, or "" when none
// renders. Each probe is first rendered alone, because the builder's unsafe
// mark covers the whole statement; naive lists the probes that did not
// render.
func buildMatchingFacesBatchSQL(probes []store.FaceProbe) (sqlText string, args []any, naive []int) {
	b := &sqlBuilder{}
	var with, branches []string
	for i, p := range probes {
		if len(p.IDs) == 0 {
			continue
		}
		if _, _, ok := buildMatchingFacesSQL(p.Query, p.IDs); !ok {
			naive = append(naive, i)
			continue
		}
		typeArg := b.arg(p.Query.EntityType)
		w, source := graphSourcePrefixed(b, "p"+strconv.Itoa(i)+"_", p.Query, typeArg, b.jsonList(p.IDs))
		with = append(with, w...)
		branches = append(branches, "SELECT "+strconv.Itoa(i)+", e.id, e.face FROM "+source)
	}
	if b.unsafe {
		return "", nil, probesWithIDs(probes)
	}
	if len(branches) == 0 {
		return "", nil, naive
	}
	return withClause(with) + strings.Join(branches, "\nUNION ALL\n"), b.args, naive
}

// probesWithIDs returns the indexes of the probes that have ids.
func probesWithIDs(probes []store.FaceProbe) []int {
	var out []int
	for i, p := range probes {
		if len(p.IDs) > 0 {
			out = append(out, i)
		}
	}
	return out
}

// buildGatePredicateSQL is [buildPredicateSQL] for an ACL read gate: a
// HasInbound / HasOutbound predicate or an Any branch, never a Related
// traversal. Its edges and endpoint rows read the live tables under a read
// instant, as pgstore's do (DEC-TDEF3GD; see instant.go).
func buildGatePredicateSQL(
	b *sqlBuilder, prefix string,
	p store.RelationPredicate, seed string, dir store.Direction, sel store.FaceSelection,
) (with []string, exists string) {
	prev := b.live
	b.live = true
	defer func() { b.live = prev }()
	return buildPredicateSQL(b, prefix, p, seed, dir, sel)
}

// buildPredicateSQL emits (CTE definitions, EXISTS body) for one relation
// predicate, as pgstore's does. The closures are bounded by
// graphquerynaive.DepthCap through [cappedDepth].
//
// The entity closure seeds from every id seed selects, whatever its face:
// graphquerynaive starts from the candidate's id, and a relation walk does not
// depend on the reader's world. Both closures follow identity-scoped edges
// only (a "" tail); content-scoped edges confer no inheritance (stage-2
// ruling D5).
//
// sel is the selection an EndpointMatch inherits when it sets none.
func buildPredicateSQL(
	b *sqlBuilder, prefix string,
	p store.RelationPredicate, seed string, dir store.Direction, sel store.FaceSelection,
) (with []string, exists string) {
	var endpointSrc string
	if len(p.Endpoints) > 0 {
		endpointsArg := b.jsonArg(p.Endpoints)
		endpointSrc = "SELECT value FROM json_each(" + endpointsArg + ")"
		if len(p.InheritThrough) > 0 && p.Depth > 0 {
			cteName := prefix + "_endpoint_closure"
			with = append(with, cteName+`(id, depth) AS (
    SELECT value, 0 FROM json_each(`+endpointsArg+`)
    UNION
    SELECT r.to_id, c.depth + 1
    FROM `+b.relationsTable()+` r
    JOIN `+cteName+` c ON r.from_id = c.id
    WHERE r.from_face = '' AND r.rel_type IN (`+b.jsonList(p.InheritThrough)+`)
      AND c.depth < `+b.arg(cappedDepth(p.Depth))+`
)`)
			endpointSrc = "SELECT id FROM " + cteName
		}
	}

	entityJoin := "e.id"
	if len(p.EntityInheritThrough) > 0 && p.EntityDepth > 0 {
		cteName := prefix + "_entity_closure"
		with = append(with, cteName+`(id, root, depth) AS (
    SELECT DISTINCT s.id, s.id, 0 FROM (`+seed+`) s
    UNION
    SELECT r.to_id, c.root, c.depth + 1
    FROM `+b.relationsTable()+` r
    JOIN `+cteName+` c ON r.from_id = c.id
    WHERE r.from_face = '' AND r.rel_type IN (`+b.jsonList(p.EntityInheritThrough)+`)
      AND c.depth < `+b.arg(cappedDepth(p.EntityDepth))+`
)`)
		entityJoin = "SELECT id FROM " + cteName + " WHERE root = e.id"
	}

	endpointCol, entityCol := "r.from_id", "r.to_id"
	if dir == store.DirectionOutgoing {
		endpointCol, entityCol = "r.to_id", "r.from_id"
	}

	alias := prefix + "_ep"
	epSel := endpointSelection(p.EndpointMatch, sel)
	var sb strings.Builder
	sb.WriteString("SELECT 1 FROM " + b.relationsTable() + " r ")
	if p.EndpointMatch != nil {
		sb.WriteString("JOIN " + b.entitiesTable() + " " + alias + " ON " + alias + ".id = " + endpointCol + " ")
	}
	sb.WriteString("WHERE ")
	if p.EndpointMatch != nil {
		sb.WriteString(endpointHopCond(b, alias, p.EndpointMatch, epSel))
	}
	if len(p.OfTypes) > 0 {
		sb.WriteString("r.rel_type IN (" + b.jsonList(p.OfTypes) + ") AND ")
	}
	// An empty Endpoints list means "any endpoint" (see pgstore).
	if endpointSrc != "" {
		sb.WriteString(endpointCol + " IN (" + endpointSrc + ") AND ")
	}
	if entityJoin == "e.id" {
		sb.WriteString(entityCol + " = e.id")
	} else {
		sb.WriteString(entityCol + " IN (" + entityJoin + ")")
	}
	// The edge's own properties, on the edge row this EXISTS names (see pgstore).
	for _, pp := range p.EdgeProps {
		sb.WriteString(" AND " + propCondOn(b, "r", pp))
	}
	with = append(with, endpointMatchSQL(b, &sb, alias, p.EndpointMatch, epSel)...)
	return with, sb.String()
}

// endpointMatchSQL appends an EndpointMatch's type, property and chained-hop
// conditions on the joined endpoint alias. sel is the endpoint's own
// selection, which its chained hops inherit.
func endpointMatchSQL(
	b *sqlBuilder, sb *strings.Builder, alias string, m *store.EndpointPredicate, sel store.FaceSelection,
) []string {
	if m == nil {
		return nil
	}
	var with []string
	if m.EntityType != "" {
		sb.WriteString(" AND " + alias + ".type = " + b.arg(m.EntityType))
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
		w, ex := nestedPredicateSQL(b, alias, *chain.pred, chain.dir, sel)
		with = append(with, w...)
		sb.WriteString(" AND " + existsCond(ex, chain.pred.Negate))
	}
	return with
}

// endpointHopCond is the leading conjunct of an endpoint-match hop: the edge
// is identity-scoped, and the endpoint row is the one sel reads and m's gate
// admits. See
// store.RelationPredicate.EndpointMatch.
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

// nestedPredicateSQL is [buildPredicateSQL] for a hop whose candidate row is
// the endpoint alias candidate rather than e. It supports no inheritance
// expansion; CheckEndpointShape refuses one up front, as in pgstore.
func nestedPredicateSQL(
	b *sqlBuilder, candidate string, p store.RelationPredicate, dir store.Direction, sel store.FaceSelection,
) (with []string, exists string) {
	endpointCol, entityCol := "r.from_id", "r.to_id"
	if dir == store.DirectionOutgoing {
		endpointCol, entityCol = "r.to_id", "r.from_id"
	}
	alias := candidate + "_ep"
	epSel := endpointSelection(p.EndpointMatch, sel)
	var sb strings.Builder
	sb.WriteString("SELECT 1 FROM " + b.relationsTable() + " r ")
	if p.EndpointMatch != nil {
		sb.WriteString("JOIN " + b.entitiesTable() + " " + alias + " ON " + alias + ".id = " + endpointCol + " ")
	}
	sb.WriteString("WHERE ")
	if p.EndpointMatch != nil {
		sb.WriteString(endpointHopCond(b, alias, p.EndpointMatch, epSel))
	}
	if len(p.OfTypes) > 0 {
		sb.WriteString("r.rel_type IN (" + b.jsonList(p.OfTypes) + ") AND ")
	}
	if len(p.Endpoints) > 0 {
		sb.WriteString(endpointCol + " IN (" + b.jsonList(p.Endpoints) + ") AND ")
	}
	sb.WriteString(entityCol + " = " + candidate + ".id")
	for _, pp := range p.EdgeProps {
		sb.WriteString(" AND " + propCondOn(b, "r", pp))
	}
	with = endpointMatchSQL(b, &sb, alias, p.EndpointMatch, epSel)
	return with, sb.String()
}

// cappedDepth bounds depth at graphquerynaive's cap, treating a negative
// depth as no expansion.
func cappedDepth(d int) int {
	if d < 0 {
		return 0
	}
	if d > graphquerynaive.DepthCap {
		return graphquerynaive.DepthCap
	}
	return d
}
