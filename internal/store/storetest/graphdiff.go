package storetest

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/store/graphquerynaive"
	"github.com/Sourcehaven-BV/rela/internal/store/memstore"
)

// graphDiffQueries is how many generated queries RunGraphDifferential checks.
const graphDiffQueries = 400

// RunGraphDifferential compares a backend's native graph queries with
// graphquerynaive, the behavioral reference, on ONE seeded store. The seed
// mixes every value shape a property can hold (strings, the empty string,
// JSON null, absent keys, lists, the empty list, integers, booleans, a real),
// awkward property names, faces, state-tailed edges, inheritance chains with
// a cycle, and dangling-free endpoints; the queries are generated from fixed
// seeds so a failure reproduces.
//
// The reference runs graphquerynaive over a memstore seeded identically, not
// over the store under test: graphquerynaive reads through ListEntities, and a
// SQL backend's ListEntities shares its world ranking with its graph queries,
// so a ranking defect would otherwise agree with itself. A backend that
// delegates to graphquerynaive exercises only its ListEntities here.
//
// Property names a SQL backend cannot render send the whole query to its
// naive fallback, so the generator uses one rarely: most queries must take
// the SQL path to test anything.
//
// The generator omits ordering by list or real values because Go and SQL
// render those sort keys differently.
func RunGraphDifferential(t *testing.T, f Factory) {
	s := f(t)
	seedGraphDiff(t, s)
	ref := memstore.New()
	seedGraphDiff(t, ref)
	c := context.Background()
	ids := []string{"GRP-1", "NOPE-1", graphDiffFacedOnly}
	for i := range graphDiffItems {
		ids = append(ids, fmt.Sprintf("ITM-%02d", i))
	}

	fails, gatedOut := 0, 0
	var valid []store.GraphQuery
	for i := range graphDiffQueries {
		rng := rand.New(rand.NewPCG(uint64(i), 0xB51C))
		q := genGraphQuery(rng)
		gated, open := gatedHop(rand.New(rand.NewPCG(uint64(i), 0x35E5)))
		through, err := graphquerynaive.MatchingFaces(c, ref, gated, ids)
		require.NoError(t, err)
		without, err := graphquerynaive.MatchingFaces(c, ref, open, ids)
		require.NoError(t, err)
		if !maps.Equal(faceCounts(through), faceCounts(without)) {
			gatedOut++
		}
		for _, variant := range []store.GraphQuery{q, widenToEmpty(q), gated} {
			if msg := diffGraphQuery(c, ref, s, variant, ids); msg != "" {
				fails++
				t.Errorf("query %d: %s\nquery: %+v", i, msg, variant)
				if fails >= 100 {
					t.Fatal("too many differences; stopping")
				}
			}
		}
		if _, err := graphquerynaive.MatchingFaces(c, ref, q, ids); err == nil {
			valid = append(valid, q)
		}
	}
	require.Greater(t, gatedOut, graphDiffQueries/10, "too few gates change an answer")
	diffMatchingFacesBatches(t, c, ref, s, valid, ids)
	diffGraphWrites(t, ref, s, ids)
}

// diffMatchingFacesBatches asks [store.GraphQueryer.MatchingFacesBatch] the
// valid queries in batches of twelve, each probe over its own slice of ids,
// and compares every answer with graphquerynaive.MatchingFaces on ref. The
// batches mix shapes a SQL backend renders with ones it sends to its naive
// fallback, and their CTEs share one statement.
func diffMatchingFacesBatches(
	t *testing.T, c context.Context, ref, s store.Store, queries []store.GraphQuery, ids []string,
) {
	t.Helper()
	const width = 12
	for start := 0; start < len(queries); start += width {
		batch := queries[start:min(start+width, len(queries))]
		probes := make([]store.FaceProbe, len(batch))
		for i, q := range batch {
			probes[i] = store.FaceProbe{Query: q, IDs: ids[(start+i)%len(ids):]}
		}
		got, err := s.MatchingFacesBatch(c, probes)
		if err != nil {
			t.Errorf("batch at %d: %v", start, err)
			continue
		}
		if len(got) != len(probes) {
			t.Fatalf("batch at %d: %d answers for %d probes", start, len(got), len(probes))
		}
		for i, p := range probes {
			want, err := graphquerynaive.MatchingFaces(c, ref, p.Query, p.IDs)
			if err != nil {
				t.Fatalf("naive MatchingFaces: %v", err)
			}
			if !maps.EqualFunc(want, got[i], slices.Equal) {
				t.Errorf("batch at %d, probe %d: naive %v, store %v\nquery: %+v", start, i, want, got[i], p.Query)
			}
		}
	}
}

// widenToEmpty is q with every non-empty [store.PropEqual] turned into
// [store.PropEqualOrEmpty]. It is derived from q rather than drawn, so adding
// the operator leaves the generators' random streams, and the coverage floors
// other differentials assert over them, unchanged.
func widenToEmpty(q store.GraphQuery) store.GraphQuery {
	q.Props = widenProps(q.Props)
	q.Narrowing = slices.Clone(q.Narrowing)
	for i := range q.Narrowing {
		q.Narrowing[i].Props = widenProps(q.Narrowing[i].Props)
	}
	q.Related = slices.Clone(q.Related)
	for i := range q.Related {
		q.Related[i].Pred.EdgeProps = widenProps(q.Related[i].Pred.EdgeProps)
		if m := q.Related[i].Pred.EndpointMatch; m != nil {
			widened := *m
			widened.Props = widenProps(m.Props)
			q.Related[i].Pred.EndpointMatch = &widened
		}
	}
	if q.Where != nil {
		w := widenCond(*q.Where)
		q.Where = &w
	}
	return q
}

func widenProps(props []store.PropPredicate) []store.PropPredicate {
	if props == nil {
		return nil
	}
	out := slices.Clone(props)
	for i, p := range out {
		if p.Op == store.PropEqual && p.Value != "" {
			out[i].Op = store.PropEqualOrEmpty
		}
	}
	return out
}

func widenCond(c store.Cond) store.Cond {
	if c.Op == store.CondProp {
		c.Prop = widenProps([]store.PropPredicate{c.Prop})[0]
		return c
	}
	args := make([]store.Cond, len(c.Args))
	for i, a := range c.Args {
		args[i] = widenCond(a)
	}
	c.Args = args
	return c
}

// diffGraphQuery returns a description of the first disagreement between s
// and graphquerynaive on q, or "".
func diffGraphQuery(c context.Context, ref, s store.Store, q store.GraphQuery, ids []string) string {
	want, wantErr := drainEntities(graphquerynaive.Run(c, ref, q))
	got, gotErr := drainEntities(s.GraphQuery(c, q))
	if (wantErr == nil) != (gotErr == nil) {
		return fmt.Sprintf("GraphQuery error: naive %v, store %v", wantErr, gotErr)
	}
	if wantErr != nil {
		return ""
	}
	if w, g := entityKeys(want), entityKeys(got); !slices.Equal(w, g) {
		return fmt.Sprintf("GraphQuery rows: naive %v, store %v", w, g)
	}
	for i := range want {
		if !propsEqual(want[i].Properties, got[i].Properties) {
			return fmt.Sprintf("GraphQuery %s properties: naive %v, store %v",
				want[i].ID, want[i].Properties, got[i].Properties)
		}
	}

	var heads []string
	for h, err := range store.GraphQueryHeaders(c, s, q) {
		if err != nil {
			return "GraphQueryHeaders: " + err.Error()
		}
		heads = append(heads, h.ID+"@"+h.Face.String())
	}
	if w := entityKeys(want); !slices.Equal(w, heads) {
		return fmt.Sprintf("GraphQueryHeaders: naive %v, store %v", w, heads)
	}

	unpaged := q
	unpaged.Limit, unpaged.Offset, unpaged.OrderBy = 0, 0, nil
	wantMatched, wantTotal, err := graphquerynaive.Count(c, ref, unpaged)
	if err != nil {
		return "naive Count: " + err.Error()
	}
	gotMatched, gotTotal, err := s.GraphCount(c, unpaged)
	if err != nil {
		return "GraphCount: " + err.Error()
	}
	if wantMatched != gotMatched {
		return fmt.Sprintf("GraphCount matched: naive %d, store %d", wantMatched, gotMatched)
	}
	if wantTotal != gotTotal {
		return fmt.Sprintf("GraphCount total: naive %d, store %d", wantTotal, gotTotal)
	}
	if n, cerr := store.CountMatched(c, s, unpaged); cerr != nil || n != wantMatched {
		return fmt.Sprintf("CountMatched: naive %d, store %d (%v)", wantMatched, n, cerr)
	}

	wantFaces, err := graphquerynaive.MatchingFaces(c, ref, unpaged, ids)
	if err != nil {
		return "naive MatchingFaces: " + err.Error()
	}
	gotFaces, err := s.MatchingFaces(c, unpaged, ids)
	if err != nil {
		return "MatchingFaces: " + err.Error()
	}
	for _, id := range ids {
		if !slices.Equal(wantFaces[id], gotFaces[id]) {
			return fmt.Sprintf("MatchingFaces[%s]: naive %v, store %v", id, wantFaces[id], gotFaces[id])
		}
	}
	if len(gotFaces) != len(wantFaces) {
		return fmt.Sprintf("MatchingFaces: naive %d ids, store %d ids", len(wantFaces), len(gotFaces))
	}
	if _, inWorld := q.Faces.World(); inWorld {
		return diffGroupQuery(c, ref, s, q)
	}
	return ""
}

// diffGroupQuery compares s's grouped read of q with the naive rows split by
// [store.GroupRows]. The group keys are q's first sort keys, or title, so
// the generators' random streams stay unchanged.
func diffGroupQuery(c context.Context, ref, s store.Store, q store.GraphQuery) string {
	q.Limit, q.Offset = 0, 0
	spec := store.GroupSpec{By: []store.OrderSpec{{Property: "title"}}, PerGroup: 2, MaxGroups: 3}
	if len(q.OrderBy) > 0 {
		n := min(2, len(q.OrderBy))
		spec.By, q.OrderBy = q.OrderBy[:n], q.OrderBy[n:]
	}
	ordered := q
	ordered.OrderBy = store.GroupOrder(q, spec)
	var rows []store.EntityHeader
	for e, err := range graphquerynaive.Run(c, ref, ordered) {
		if err != nil {
			return "naive grouped Run: " + err.Error()
		}
		rows = append(rows, store.HeaderOf(e))
	}
	want := groupSummary(store.GroupRows(rows, spec))
	page, err := store.GraphGroupHeaders(c, s, q, spec)
	if err != nil {
		return "GraphGroupHeaders: " + err.Error()
	}
	if got := groupSummary(page); want != got {
		return fmt.Sprintf("GraphGroupHeaders by %+v: naive %s, store %s", spec.By, want, got)
	}
	return ""
}

func groupSummary(p store.GroupPage) string {
	var sb strings.Builder
	for _, g := range p.Groups {
		fmt.Fprintf(&sb, "%v=%d[", g.Key, g.Total)
		for _, h := range g.Rows {
			sb.WriteString(h.ID + "@" + h.Face.String() + " ")
		}
		sb.WriteString("] ")
	}
	fmt.Fprintf(&sb, "truncated=%v", p.Truncated)
	return sb.String()
}

func drainEntities(seq func(func(*entity.Entity, error) bool)) ([]*entity.Entity, error) {
	var out []*entity.Entity
	for e, err := range seq {
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func entityKeys(es []*entity.Entity) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.ID + "@" + e.Face.String()
	}
	return out
}

func propsEqual(a, b map[string]any) bool {
	return fmt.Sprint(a) == fmt.Sprint(b)
}

// graphDiffItems is how many candidate entities the seed creates.
const graphDiffItems = 24

// graphDiffProps are the property names the generator filters on. They
// include names a SQL backend must quote inside a JSON path.
var graphDiffProps = []string{"status", "title", "prio", "flag", "it's", "a.b", "sp ace", "ünï"}

// graphDiffUnsafeProp is a name no SQL backend renders as a literal JSON path.
// The generator picks it rarely; see RunGraphDifferential.
const graphDiffUnsafeProp = `quo"te`

// graphDiffOrderProps are the properties the generator sorts by: never a list
// or a real, whose text forms differ between Go and SQL.
var graphDiffOrderProps = []string{"title", "prio", "flag", "it's"}

// graphDiffValues is the value mix, cycled over the items per property.
var graphDiffValues = []any{
	"open", "closed", "", nil, "absent", []any{"open", "x"}, []any{}, 5, true, 1.5,
	"alpha", "Zed", "ñandú", false, 10, 9, []any{"closed"}, "x",
	// Integer-shaped strings and integers at the int64 edge, for
	// [store.OrderInteger]. A real beyond int64 is left out: under
	// [store.OrderText] sqlite writes 1e19 as "1.0e+19" and Go as "1e+19".
	// pgstore's TestIntegerExprAgreesWithGo covers such values.
	"7", "+3", "007", " 7", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
	"1e19", float64(4), -2.5,
	// Days and near-days, for [store.OrderDate].
	"2026-12-04", "2024-02-29", "2026-02-30", "2026-13-01", "0000-01-01", "2026-12-04T00:00:00Z",
	"1900-02-29", "2000-02-29", "2026-04-31", "2026-12-00",
}

// graphDiffScalars is the value mix for the sort properties: no lists and no
// reals.
var graphDiffScalars = []any{"open", "", nil, "absent", 5, true, "alpha", "Zed", "ñandú", false, 10, 9, "x", "it's"}

// graphDiffRefs is the value mix of the object property graphDiffRefProp,
// which only [store.PropKeyEqual] predicates target (TKT-SM20FG). Kept off
// the other properties because the other operators read an object's text
// form, which no backend is asked to agree on.
var graphDiffRefs = []any{
	map[string]any{"id": "42"}, map[string]any{"id": "43", "url": "https://x.test"}, map[string]any{"id": 42},
	"42", []any{"42"}, "absent", map[string]any{}, map[string]any{"id": ""}, map[string]any{"url": "42"},
}

// graphDiffRefProp is the object-valued property; see graphDiffRefs.
const graphDiffRefProp = "ref"

// graphDiffIntTargets are the OrderInteger comparison values.
var graphDiffIntTargets = []string{"0", "1", "5", "7", "9", "10", "-3", "9223372036854775807", "-9223372036854775808"}

// graphDiffDateTargets are the OrderDate comparison values.
var graphDiffDateTargets = []string{"2026-12-04", "2024-02-29", "2024-03-01", "0000-01-01", "9999-12-31", "1900-03-01", "2000-02-29"}

// graphDiffTargets are the comparison values the generator picks from.
var graphDiffTargets = []string{"open", "closed", "", "5", "true", "1.5", "x", "alpha", "Zed", "10", "9", "false", "m"}

func seedGraphDiff(t *testing.T, s store.Store) {
	t.Helper()
	c := context.Background()
	draft, err := entity.ParseFace("draft")
	require.NoError(t, err)
	published, err := entity.ParseFace("published")
	require.NoError(t, err)

	for i := 1; i <= 4; i++ {
		g := entity.New(fmt.Sprintf("GRP-%d", i), "group")
		g.Properties = map[string]any{"status": []string{"open", "closed", "open", ""}[i-1], "title": fmt.Sprintf("g%d", i)}
		require.NoError(t, s.CreateEntity(c, g))
	}
	for i := range graphDiffItems {
		props := map[string]any{}
		for j, p := range append(slices.Clone(graphDiffProps), graphDiffUnsafeProp) {
			mix := graphDiffValues
			if slices.Contains(graphDiffOrderProps, p) {
				mix = graphDiffScalars
			}
			v := mix[(i*(j+2)+j)%len(mix)]
			if v == "absent" {
				continue
			}
			props[p] = v
		}
		if v := graphDiffRefs[(i*5+1)%len(graphDiffRefs)]; v != "absent" {
			props[graphDiffRefProp] = v
		}
		e := entity.New(fmt.Sprintf("ITM-%02d", i), "item")
		e.Properties = props
		require.NoError(t, s.CreateEntity(c, e))
		for k, face := range []entity.Face{draft, published} {
			if (i+k)%3 != 0 {
				continue
			}
			fe := entity.New(e.ID, "item")
			fe.Face = face
			fe.Properties = map[string]any{
				"status": []string{"open", "closed"}[(i+k)%2],
				"title":  fmt.Sprintf("%s-%s", face, e.ID),
				"prio":   i % 4,
			}
			require.NoError(t, s.CreateEntity(c, fe))
		}
	}

	// Every edge carries an "until" value from graphDiffEdgeValues in turn,
	// so EdgeProps meet dates, empties, lists, numbers and non-dates.
	relN := 0
	rel := func(from, typ, to string, face entity.Face) {
		props := map[string]any{}
		if v := graphDiffEdgeValues[relN%len(graphDiffEdgeValues)]; v != "absent" {
			props[graphDiffEdgeProp] = v
		}
		relN++
		_, err := s.CreateRelation(c, entity.RelationKey{From: from, FromFace: face, Type: typ, To: to},
			&store.RelationData{Properties: props})
		require.NoError(t, err)
	}
	// Groups form a chain with a cycle, for the endpoint closure.
	rel("GRP-1", "partOf", "GRP-2", "")
	rel("GRP-2", "partOf", "GRP-3", "")
	rel("GRP-3", "partOf", "GRP-1", "")
	rel("GRP-3", "partOf", "GRP-4", "")
	for i := range graphDiffItems {
		id := fmt.Sprintf("ITM-%02d", i)
		if i%3 == 0 {
			rel(id, "implements", fmt.Sprintf("GRP-%d", i%4+1), "")
		}
		if i%5 == 1 {
			rel(id, "tracks", fmt.Sprintf("GRP-%d", (i+1)%4+1), "")
		}
		if i%4 == 2 {
			// Items form parent chains, for the entity closure.
			rel(id, "childOf", fmt.Sprintf("ITM-%02d", (i+5)%graphDiffItems), "")
		}
		if i%7 == 3 && i%3 == 0 {
			rel(id, "implements", "GRP-4", draft)
		}
		if i%6 == 5 {
			rel(fmt.Sprintf("GRP-%d", i%4+1), "owns", id, "")
		}
	}

	// A family with no default row, joined to the graph by identity edges,
	// and a content-tailed closure edge: the entity closure seeds per id and
	// follows "" tails only (stage-2 ruling D5).
	only := entity.New(graphDiffFacedOnly, "item")
	only.Face = published
	only.Properties = map[string]any{"status": "open", "title": "faced-only", "prio": 1}
	require.NoError(t, s.CreateEntity(c, only))
	rel(graphDiffFacedOnly, "childOf", "ITM-02", "")
	rel(graphDiffFacedOnly, "implements", "GRP-1", "")
	rel("ITM-03", "childOf", "ITM-10", draft)
}

// graphDiffEdgeProp is the edge property EdgeProps predicates test, and
// graphDiffEdgeValues the values the seeded edges hold in turn ("absent"
// leaves it unset).
const graphDiffEdgeProp = "until"

var graphDiffEdgeValues = []any{
	"2026-12-31", "absent", "2026-01-01", "", []any{"2026-12-31"}, "garbage", 5, "2026-06-15", "3",
	"2026-6-15", "２０２６-01-01",
}

// genEdgeProp draws an EdgeProps predicate on [graphDiffEdgeProp].
func genEdgeProp(rng *rand.Rand) store.PropPredicate {
	if rng.IntN(4) == 0 {
		return store.PropPredicate{Property: graphDiffEdgeProp, Op: store.PropIsDate}
	}
	ops := []store.PropOp{store.PropEqual, store.PropNotEqual, store.PropNotEqualOrEmpty,
		store.PropGreaterEqual, store.PropLessEqual}
	p := store.PropPredicate{
		Property: graphDiffEdgeProp, Op: pick(rng, ops),
		Value: pick(rng, []string{"2026-06-15", "2026-12-31", "2027-01-01", "", "5", "9999-12-31"}),
	}
	p.Scalar = (p.Op == store.PropEqual || p.Op == store.PropNotEqualOrEmpty) && rng.IntN(2) == 0
	return p
}

// graphDiffFacedOnly is the seeded item that exists only at a named face.
const graphDiffFacedOnly = "ITM-FO"

func pick[T any](rng *rand.Rand, xs []T) T { return xs[rng.IntN(len(xs))] }

func pickSome[T any](rng *rand.Rand, xs []T, most int) []T {
	n := rng.IntN(most + 1)
	out := make([]T, 0, n)
	for range n {
		out = append(out, pick(rng, xs))
	}
	return out
}

func genProp(rng *rand.Rand) store.PropPredicate {
	if rng.IntN(8) == 0 {
		return store.PropPredicate{
			Property: graphDiffRefProp, Op: store.PropKeyEqual, Key: pick(rng, []string{"id", "url"}),
			Value: pick(rng, []string{"42", "43", "x", "https://x.test"}),
		}
	}
	ordered := []store.PropOp{store.PropGreaterEqual, store.PropLessEqual, store.PropGreater, store.PropLess}
	ops := append([]store.PropOp{store.PropEqual, store.PropNotEqual, store.PropNotEqualOrEmpty}, ordered...)
	prop := pick(rng, graphDiffProps)
	if rng.IntN(40) == 0 {
		prop = graphDiffUnsafeProp
	}
	p := store.PropPredicate{Property: prop, Op: pick(rng, ops), Value: pick(rng, graphDiffTargets)}
	p.Scalar = (p.Op == store.PropEqual || p.Op == store.PropNotEqualOrEmpty) && rng.IntN(2) == 0
	if slices.Contains(ordered, p.Op) {
		switch rng.IntN(4) {
		case 1:
			p.Kind = store.OrderString
		case 2:
			p.Kind, p.Value = store.OrderInteger, pick(rng, graphDiffIntTargets)
		case 3:
			p.Kind, p.Value = store.OrderDate, pick(rng, graphDiffDateTargets)
		}
	}
	return p
}

func genRelation(rng *rand.Rand, nested bool) store.RelationPredicate {
	p := store.RelationPredicate{
		OfTypes:   pickSome(rng, []string{"implements", "tracks", "owns", "childOf"}, 2),
		Endpoints: pickSome(rng, []string{"GRP-1", "GRP-2", "GRP-3", "GRP-4", "ITM-07", "NOPE-1"}, 2),
		Negate:    rng.IntN(4) == 0,
	}
	if !nested && rng.IntN(3) == 0 {
		p.InheritThrough, p.Depth = []string{"partOf"}, rng.IntN(store.MaxRelationDepth+1)
	}
	if !nested && rng.IntN(4) == 0 {
		p.EntityInheritThrough, p.EntityDepth = []string{"childOf"}, rng.IntN(store.MaxRelationDepth+1)
	}
	if rng.IntN(3) == 0 {
		for range rng.IntN(2) + 1 {
			p.EdgeProps = append(p.EdgeProps, genEdgeProp(rng))
		}
	}
	if rng.IntN(3) == 0 {
		m := &store.EndpointPredicate{EntityType: pick(rng, []string{"", "group", "item"})}
		for range rng.IntN(2) {
			m.Props = append(m.Props, genProp(rng))
		}
		if !nested && rng.IntN(3) == 0 {
			hop := genRelation(rng, true)
			m.HasOutbound = &hop
		}
		if rng.IntN(3) == 0 {
			// An endpoint's own selection overrides the query's; a faced
			// endpoint type ("item") is where the modes differ.
			m.Faces = genSelection(rng, []entity.Face{"", "draft", "published"})
		}
		p.EndpointMatch = m
	}
	return p
}

// genSelection picks one of the face selection modes: the default world,
// three non-default worlds, every face, or a face set (possibly empty).
func genSelection(rng *rand.Rand, faces []entity.Face) store.FaceSelection {
	switch rng.IntN(6) {
	case 1:
		return store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
			"item": {Chain: []entity.Face{"published"}, Fallback: store.FallbackDefaultState},
		}))
	case 2:
		return store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
			"item": {Chain: []entity.Face{"draft", "published"}, Fallback: store.FallbackExclude},
		}))
	case 3:
		// A world that does not scope the queried type collapses to default.
		return store.InWorld(store.NewWorldScope(map[string]store.TypeResolution{
			"group": {Chain: []entity.Face{"draft"}, Fallback: store.FallbackExclude},
		}))
	case 4:
		return store.AllFaces()
	case 5:
		return store.AtFaces(pickSome(rng, faces, 2)...)
	default:
		return store.InWorld(store.TrivialScope())
	}
}

func genGraphQuery(rng *rand.Rand) store.GraphQuery {
	q := store.GraphQuery{EntityType: "item"} // Faces is drawn below
	for range rng.IntN(3) {
		q.Props = append(q.Props, genProp(rng))
	}
	if rng.IntN(3) == 0 {
		p := genRelation(rng, false)
		q.HasInbound = &p
	}
	if rng.IntN(3) == 0 {
		p := genRelation(rng, false)
		q.HasOutbound = &p
	}
	for range rng.IntN(2) {
		q.Related = append(q.Related, store.DirectedRelation{Pred: genRelation(rng, false), Incoming: rng.IntN(2) == 0})
	}
	faces := []entity.Face{"", "draft", "published"}
	if rng.IntN(4) == 0 {
		for range rng.IntN(3) + 1 {
			br := store.GraphBranch{FaceIn: pickSome(rng, faces, 2)}
			if rng.IntN(2) == 0 {
				p := genRelation(rng, false)
				br.HasInbound = &p
			}
			for range rng.IntN(3) {
				br.Props = append(br.Props, genProp(rng))
			}
			q.Any = append(q.Any, br)
		}
	}
	if rng.IntN(4) == 0 {
		for range rng.IntN(2) + 1 {
			q.Narrowing = append(q.Narrowing, store.NarrowBranch{Props: []store.PropPredicate{genProp(rng)}})
		}
	}
	if rng.IntN(3) == 0 {
		c := genCond(rng, 0)
		q.Where = &c
	}
	q.Faces = genSelection(rng, faces)
	if rng.IntN(5) == 0 {
		q.FaceIn = pickSome(rng, faces, 2)
	}
	for range rng.IntN(3) {
		spec := store.OrderSpec{Property: pick(rng, graphDiffOrderProps), Descending: rng.IntN(2) == 0}
		if rng.IntN(3) == 0 {
			spec.Values = []string{"Zed", "alpha", "5", "true", "it's"}
		}
		q.OrderBy = append(q.OrderBy, spec)
	}
	if rng.IntN(3) == 0 {
		q.Limit = rng.IntN(6)
	}
	if rng.IntN(3) == 0 {
		q.Offset = rng.IntN(8)
	}
	return q
}

// genCond draws a [store.Cond] tree up to three levels deep, over property
// predicates (ordered ones of every kind included) and relation checks.
func genCond(rng *rand.Rand, depth int) store.Cond {
	n := rng.IntN(6)
	if depth >= 3 {
		n = rng.IntN(2)
	}
	switch n {
	case 0:
		return store.PropLeaf(genProp(rng))
	case 1:
		pred := genRelation(rng, depth > 0)
		pred.Negate = false // a tree negates with NotCond
		return store.RelatedCond(store.DirectedRelation{Pred: pred, Incoming: rng.IntN(2) == 0})
	case 2, 3:
		args := make([]store.Cond, rng.IntN(4))
		for i := range args {
			args[i] = genCond(rng, depth+1)
		}
		if n == 2 {
			return store.AndCond(args...)
		}
		return store.OrCond(args...)
	default:
		return store.NotCond(genCond(rng, depth+1))
	}
}

// diffGraphWrites reuses the differential fixture after the read-only probes.
// A small pool of subjects forces repeat edits, edge removals and reinsertions.
func diffGraphWrites(t *testing.T, ref, s store.Store, ids []string) {
	t.Helper()
	ctx := context.Background()
	rng := rand.New(rand.NewPCG(0x71a, 0x55))
	linked := map[string]bool{}
	all := store.GraphQuery{EntityType: "item", Faces: store.AllFaces()}
	edges := all
	edges.HasOutbound = &store.RelationPredicate{OfTypes: []string{"tracks"}, Endpoints: []string{"GRP-4"}}
	active := all
	active.Props = []store.PropPredicate{{Property: "status", Op: store.PropEqual, Value: "active"}}
	for step := range 24 {
		id := pick(rng, []string{"ITM-00", "ITM-03", "ITM-09", "ITM-12"})
		if rng.IntN(2) == 0 {
			toggleGraphEdge(t, ctx, ref, s, id, linked[id])
			linked[id] = !linked[id]
		} else {
			editGraphDraft(t, ctx, ref, s, id, step)
		}
		for _, q := range []store.GraphQuery{all, edges, active, genGraphQuery(rng)} {
			require.Empty(t, diffGraphQuery(ctx, ref, s, q, ids), "step %d subject %s query %+v", step, id, q)
		}
	}
}

func toggleGraphEdge(t *testing.T, ctx context.Context, ref, s store.Store, id string, remove bool) {
	t.Helper()
	key := entity.RelationKey{From: id, Type: "tracks", To: "GRP-4"}
	for _, target := range []store.Store{ref, s} {
		if remove {
			require.NoError(t, target.DeleteRelation(ctx, key))
		} else {
			_, err := target.CreateRelation(ctx, key, &store.RelationData{})
			require.NoError(t, err)
		}
	}
}

func editGraphDraft(t *testing.T, ctx context.Context, ref, s store.Store, id string, step int) {
	t.Helper()
	draft, err := entity.ParseRef(id + "@draft")
	require.NoError(t, err)
	row, err := ref.GetEntity(ctx, draft)
	require.NoError(t, err)
	if row.Properties["status"] == "active" {
		delete(row.Properties, "status")
	} else {
		row.Properties["status"] = "active"
	}
	row.Properties["prio"] = step
	require.NoError(t, ref.UpdateEntity(ctx, row.Clone()))
	require.NoError(t, s.UpdateEntity(ctx, row.Clone()))
}
