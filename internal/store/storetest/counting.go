package storetest

import (
	"context"
	"iter"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// Counting decorates a store.Store and counts every read call by method
// name, so a test can pin how many store round-trips an operation costs —
// the backend-agnostic twin of the SQL accounting a postgres request gets
// through store.QueryStats (TKT-1U8XYN). An N+1 in a handler is N store
// calls whatever the backend, which is why this counts calls, not SQL.
//
// It also counts the rows each read returned (TKT-A6A97WV): every entity,
// relation or header an iterator yields or a page carries, every row a
// point read finds, every face, mention source, successor and roll-up
// result. A matched count or a highest id is a number, not a row, and adds
// none. Calls alone miss the opposite defect to an N+1: ONE call that
// scans every row. [AssertScaleFree] catches it by comparing both numbers
// at two store sizes. Rows are counted as the caller consumes them, so a
// caller that stops an iterator early is charged only for what it read.
// store.QueryStats reports statements and time but no rows, so there is no
// postgres row count to add.
//
// Reads are counted; writes pass through uncounted (a test seeds through
// the same handle, and seeding is not the thing under measurement). The
// optional capabilities a consumer type-asserts are forwarded: the header
// readers and pager, the matched counter and the mention index (counted),
// soft delete (a write, so uncounted), and the transaction view (its reads
// counted too).
type Counting struct {
	*callCounts
	passthrough
	countedEntities
	countedRelations
	countedGraph
}

// passthrough promotes the wrapped store's methods one level below the
// counted ones, so a counted read wins and the rest passes through.
type passthrough struct{ store.Store }

// counted is what every counted group of reads needs: the store that
// answers, and the counters the answer is charged to.
type counted struct {
	inner store.Store
	*callCounts
}

// The groups of counted reads: of entities, of relations, and the graph
// queries.
type (
	countedEntities  struct{ counted }
	countedRelations struct{ counted }
	countedGraph     struct{ counted }
)

// callCounts is the counter state of a [Counting] and its readout. A
// transaction view shares it by pointer with its parent, so a read inside
// Tx takes the same lock as a read outside it.
type callCounts struct {
	mu    sync.Mutex
	calls map[string]int
	rows  map[string]int
}

// NewCounting wraps s.
func NewCounting(s store.Store) *Counting {
	return newCounting(s, &callCounts{calls: map[string]int{}, rows: map[string]int{}})
}

func newCounting(s store.Store, counts *callCounts) *Counting {
	base := counted{inner: s, callCounts: counts}
	return &Counting{
		callCounts:       counts,
		passthrough:      passthrough{s},
		countedEntities:  countedEntities{base},
		countedRelations: countedRelations{base},
		countedGraph:     countedGraph{base},
	}
}

func (c *callCounts) hit(method string) {
	c.mu.Lock()
	c.calls[method]++
	c.mu.Unlock()
}

// addRowsOK charges n returned rows to method unless the call failed. A
// failed call returns no rows, as a row read with an error is not a row.
func (c *callCounts) addRowsOK(method string, n int, err error) {
	if err == nil {
		c.addRows(method, n)
	}
}

// addRows charges n returned rows to method.
func (c *callCounts) addRows(method string, n int) {
	if n == 0 {
		return
	}
	c.mu.Lock()
	c.rows[method] += n
	c.mu.Unlock()
}

// Reset clears the counters.
func (c *callCounts) Reset() {
	c.mu.Lock()
	c.calls = map[string]int{}
	c.rows = map[string]int{}
	c.mu.Unlock()
}

// Cost returns the read calls and rows since the last Reset.
func (c *callCounts) Cost() Cost {
	rows := 0
	c.mu.Lock()
	for _, v := range c.rows {
		rows += v
	}
	c.mu.Unlock()
	return Cost{Calls: c.Reads(), Rows: rows}
}

// Reads returns the total number of read calls since the last Reset.
func (c *callCounts) Reads() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, v := range c.calls {
		n += v
	}
	return n
}

// Calls returns a copy of the per-method counters.
func (c *callCounts) Calls() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int, len(c.calls))
	maps.Copy(out, c.calls)
	return out
}

// String renders the counters as "Method=calls/rows Method=calls/rows",
// sorted, for test failure messages.
func (c *callCounts) String() string {
	c.mu.Lock()
	calls := maps.Clone(c.calls)
	rows := maps.Clone(c.rows)
	c.mu.Unlock()
	keys := make([]string, 0, len(calls))
	for k := range calls {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(itoa(calls[k]))
		b.WriteByte('/')
		b.WriteString(itoa(rows[k]))
	}
	return b.String()
}

// countRows wraps seq so every row it yields without an error is charged
// to method on c.
func countRows[T any](c *callCounts, method string, seq iter.Seq2[T, error]) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for v, err := range seq {
			if err == nil {
				c.addRows(method, 1)
			}
			if !yield(v, err) {
				return
			}
		}
	}
}

// pointRow charges one row to method when a point read found it.
func pointRow[T any](c *callCounts, method string, v *T, err error) (*T, error) {
	if err == nil && v != nil {
		c.addRows(method, 1)
	}
	return v, err
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

func (c countedEntities) GetEntity(ctx context.Context, ref entity.Ref) (*entity.Entity, error) {
	c.hit("GetEntity")
	e, err := c.inner.GetEntity(ctx, ref)
	return pointRow(c.callCounts, "GetEntity", e, err)
}

func (c countedEntities) ListEntities(ctx context.Context, q store.EntityQuery) iter.Seq2[*entity.Entity, error] {
	c.hit("ListEntities")
	return countRows(c.callCounts, "ListEntities", c.inner.ListEntities(ctx, q))
}

func (c countedEntities) ListEntitiesPage(
	ctx context.Context, q store.EntityQuery,
) (store.Page[*entity.Entity], error) {
	c.hit("ListEntitiesPage")
	p, err := c.inner.ListEntitiesPage(ctx, q)
	c.addRowsOK("ListEntitiesPage", len(p.Items), err)
	return p, err
}

func (c countedEntities) CountEntities(ctx context.Context, q store.EntityQuery) (int, error) {
	c.hit("CountEntities")
	return c.inner.CountEntities(ctx, q)
}

// IDTakenFolded counts the call; the answer is a bool, not a row.
func (c countedEntities) IDTakenFolded(ctx context.Context, id, except string) (bool, error) {
	c.hit("IDTakenFolded")
	return c.inner.IDTakenFolded(ctx, id, except)
}

// StoredSpellings counts one row per spelling found.
func (c countedEntities) StoredSpellings(ctx context.Context, ids []string) (map[string]string, error) {
	c.hit("StoredSpellings")
	out, err := c.inner.StoredSpellings(ctx, ids)
	c.addRowsOK("StoredSpellings", len(out), err)
	return out, err
}

func (c countedEntities) HighestID(ctx context.Context, prefix string) (int, error) {
	c.hit("HighestID")
	return c.inner.HighestID(ctx, prefix)
}

func (c countedRelations) GetRelation(ctx context.Context, k entity.RelationKey) (*entity.Relation, error) {
	c.hit("GetRelation")
	r, err := c.inner.GetRelation(ctx, k)
	return pointRow(c.callCounts, "GetRelation", r, err)
}

func (c countedRelations) ListRelations(ctx context.Context, q store.RelationQuery) iter.Seq2[*entity.Relation, error] {
	c.hit("ListRelations")
	return countRows(c.callCounts, "ListRelations", c.inner.ListRelations(ctx, q))
}

func (c countedRelations) ListRelationsPage(
	ctx context.Context, q store.RelationQuery,
) (store.Page[*entity.Relation], error) {
	c.hit("ListRelationsPage")
	p, err := c.inner.ListRelationsPage(ctx, q)
	c.addRowsOK("ListRelationsPage", len(p.Items), err)
	return p, err
}

func (c countedRelations) CountRelations(ctx context.Context, q store.RelationQuery) (int, error) {
	c.hit("CountRelations")
	return c.inner.CountRelations(ctx, q)
}

func (c countedGraph) GraphQuery(ctx context.Context, q store.GraphQuery) iter.Seq2[*entity.Entity, error] {
	c.hit("GraphQuery")
	return countRows(c.callCounts, "GraphQuery", c.inner.GraphQuery(ctx, q))
}

func (c countedGraph) GraphCount(ctx context.Context, q store.GraphQuery) (matched, total int, err error) {
	c.hit("GraphCount")
	return c.inner.GraphCount(ctx, q)
}

func (c countedGraph) MatchingFaces(
	ctx context.Context, q store.GraphQuery, ids []string,
) (map[string][]entity.Face, error) {
	c.hit("MatchingFaces")
	faces, err := c.inner.MatchingFaces(ctx, q, ids)
	n := 0
	for _, fs := range faces {
		n += len(fs)
	}
	c.addRowsOK("MatchingFaces", n, err)
	return faces, err
}

func (c countedGraph) MatchingFacesBatch(
	ctx context.Context, probes []store.FaceProbe,
) ([]map[string][]entity.Face, error) {
	c.hit("MatchingFacesBatch")
	answers, err := c.inner.MatchingFacesBatch(ctx, probes)
	n := 0
	for _, faces := range answers {
		for _, fs := range faces {
			n += len(fs)
		}
	}
	c.addRowsOK("MatchingFacesBatch", n, err)
	return answers, err
}

// GraphQueryHeaders forwards to the wrapped store's native header query, or
// to the generic projection of GraphQuery — either way one read.
func (c countedGraph) GraphQueryHeaders(ctx context.Context, q store.GraphQuery) iter.Seq2[store.EntityHeader, error] {
	c.hit("GraphQueryHeaders")
	return countRows(c.callCounts, "GraphQueryHeaders", store.GraphQueryHeaders(ctx, c.inner, q))
}

// CountMatched forwards to the wrapped store's matched counter, or to
// GraphCount's matched half — either way one read.
func (c countedGraph) CountMatched(ctx context.Context, q store.GraphQuery) (int, error) {
	c.hit("CountMatched")
	return store.CountMatched(ctx, c.inner, q)
}

// GraphGroupHeaders forwards to the wrapped store's grouped read, counted
// as one read of the rows it returns. A store without one runs the generic
// fallback through this decorator, so each of the fallback's own reads is
// counted.
func (c countedGraph) GraphGroupHeaders(
	ctx context.Context, q store.GraphQuery, spec store.GroupSpec,
) (store.GroupPage, error) {
	gp, ok := c.inner.(store.GroupPager)
	if !ok {
		return store.GraphGroupHeaders(ctx, groupFallback{c}, q, spec)
	}
	c.hit("GraphGroupHeaders")
	page, err := gp.GraphGroupHeaders(ctx, q, spec)
	n := 0
	for _, g := range page.Groups {
		n += len(g.Rows)
	}
	c.addRowsOK("GraphGroupHeaders", n, err)
	return page, err
}

// groupFallback hides the native grouped read from the generic one, so the
// fallback reads through the counted methods.
type groupFallback struct{ store.GraphQueryer }

// Rollup forwards to the wrapped store's native roll-up, counted as one
// read. A store without one runs the generic fallback through this
// decorator, so each of the fallback's own reads is counted.
func (c *Counting) Rollup(ctx context.Context, q store.RollupQuery) (map[string]store.RollupResult, error) {
	if r, ok := c.Store.(store.Rollupper); ok {
		c.hit("Rollup")
		res, err := r.Rollup(ctx, q)
		c.addRowsOK("Rollup", len(res), err)
		return res, err
	}
	return store.RollupGeneric(ctx, c, q)
}

// ListEntityHeaders forwards to the wrapped store's header reader, or to
// the generic projection when it has none — either way it is counted as
// one read.
func (c countedEntities) ListEntityHeaders(
	ctx context.Context, q store.EntityQuery,
) iter.Seq2[store.EntityHeader, error] {
	c.hit("ListEntityHeaders")
	return countRows(c.callCounts, "ListEntityHeaders", store.ListEntityHeaders(ctx, c.inner, q))
}

// ListEntityHeadersPage forwards to the wrapped store's header pager, or to
// the projection of its ListEntitiesPage when it has none. Either way it is
// counted as one read.
func (c countedEntities) ListEntityHeadersPage(
	ctx context.Context, q store.EntityQuery,
) (store.Page[store.EntityHeader], error) {
	c.hit("ListEntityHeadersPage")
	p, err := store.ListEntityHeadersPage(ctx, c.inner, q)
	c.addRowsOK("ListEntityHeadersPage", len(p.Items), err)
	return p, err
}

// MentionSources forwards to the wrapped store's mention index, counted as
// one read. A store without one fails the call: no index means no answer,
// not an empty one.
func (c countedEntities) MentionSources(
	ctx context.Context, target string, after entity.Ref, limit int,
) ([]entity.Ref, error) {
	c.hit("MentionSources")
	refs, err := mentionSourcesOf(ctx, c.inner, target, after, limit)
	c.addRowsOK("MentionSources", len(refs), err)
	return refs, err
}

// Successors forwards to the wrapped store's retired ids, counted as one
// read.
func (c countedEntities) Successors(ctx context.Context, ids []string) (map[string]string, error) {
	c.hit("Successors")
	succ, err := successorsOf(ctx, c.inner, ids)
	c.addRowsOK("Successors", len(succ), err)
	return succ, err
}

// Unwrap returns the wrapped store, so a lookup keyed on the backend type
// (the database handle piles and state share) still finds it; see
// [store.Decorator].
func (c *Counting) Unwrap() store.Store { return c.Store }

// SoftDelete forwards the wrapped store's soft-delete capability. See
// [forwardedSoftDeleter] for a store without one.
func (c *Counting) SoftDelete() store.SoftDeleter {
	return forwardedSoftDeleter(c.Store)
}

// Tx forwards the transaction, wrapping the view so reads inside it count.
// The view shares the parent's counter state, lock included.
func (c *Counting) Tx(ctx context.Context, fn func(store.Store) error) error {
	return c.Store.Tx(ctx, func(view store.Store) error {
		return fn(newCounting(view, c.callCounts))
	})
}
