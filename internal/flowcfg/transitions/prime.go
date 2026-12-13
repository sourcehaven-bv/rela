package transitions

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
)

// BatchGraphLookup is the optional page form of [GraphLookup]: it returns
// the outgoing edge counts of every row in one store query, each counted as
// [GraphLookup.OutgoingCounts] counts it. A row with no outgoing edge may be
// absent from the result.
type BatchGraphLookup interface {
	OutgoingCountsBatch(ctx context.Context, from []entity.Ref) (map[entity.Ref]map[string]int, error)
}

// primeMemoKey keys the memo by the [Transitions] that built it, so a ctx
// primed under one compiled snapshot is never read by another.
type primeMemoKey struct{ s *Transitions }

// primeMemo holds, per type, the page's answers for one read operation: the
// bound `related(...)` per id, and the outgoing edge counts per row.
type primeMemo struct {
	mu         sync.Mutex
	traversals map[string]map[string]edgeTraversal
	counts     map[string]map[entity.Ref]primedCounts
}

type primedRow struct {
	traversal    edgeTraversal
	hasTraversal bool
	counts       primedCounts
	hasCounts    bool
}

// pageOfType is one type's rows on a page: its distinct ids, for the
// traversal bind, and its distinct rows, for the edge counts.
type pageOfType struct {
	ids  []string
	rows []entity.Ref
}

// PrimeTraversals answers, for a page of rows, what the `when:`s of their
// types' machines read from the graph: every `related(...)` with one bind per
// type, and, when lookup has [BatchGraphLookup], the outgoing counts behind
// has_relation and count_relations with one query per type. It returns a ctx
// carrying the answers; [Transitions.Performable] on that ctx reads them
// instead of querying per row. A row that was not primed is answered live,
// so priming is an optimization and never a correctness condition.
//
// Read paths only: the answers are a snapshot, so [Transitions.EnforceUpdate]
// ignores them.
func (s *Transitions) PrimeTraversals(
	ctx context.Context, rows []*entity.Entity, lookup GraphLookup,
) context.Context {
	if s.Empty() {
		return ctx
	}
	batch, _ := lookup.(BatchGraphLookup)
	pages := map[string]*pageOfType{}
	seenID := map[[2]string]bool{}
	seenRow := map[entity.Ref]bool{}
	for _, e := range rows {
		if e == nil || e.ID == "" || len(s.propType[e.Type]) == 0 {
			continue
		}
		page := pages[e.Type]
		if page == nil {
			page = &pageOfType{}
			pages[e.Type] = page
		}
		if k := [2]string{e.Type, e.ID}; !seenID[k] {
			seenID[k] = true
			page.ids = append(page.ids, e.ID)
		}
		if ref := e.Ref(); !seenRow[ref] {
			seenRow[ref] = true
			page.rows = append(page.rows, ref)
		}
	}
	key := primeMemoKey{s: s}
	memo, ok := ctx.Value(key).(*primeMemo)
	if !ok {
		memo = &primeMemo{
			traversals: map[string]map[string]edgeTraversal{},
			counts:     map[string]map[entity.Ref]primedCounts{},
		}
		ctx = context.WithValue(ctx, key, memo)
	}
	for typ, page := range pages {
		traversals, counts := s.primeType(ctx, typ, page, batch)
		memo.store(typ, traversals, counts)
	}
	return ctx
}

// store merges one type's primed answers into the memo.
func (m *primeMemo) store(
	typ string, traversals map[string]edgeTraversal, counts map[entity.Ref]primedCounts,
) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if traversals != nil {
		if m.traversals[typ] == nil {
			m.traversals[typ] = map[string]edgeTraversal{}
		}
		maps.Copy(m.traversals[typ], traversals)
	}
	if counts != nil {
		if m.counts[typ] == nil {
			m.counts[typ] = map[entity.Ref]primedCounts{}
		}
		maps.Copy(m.counts[typ], counts)
	}
}

// primeType answers one type's page: its `related(...)` with one bind over
// the ids, and its edge counts with one batch query over the rows when batch
// is set. Traversal answers are per id; counts are per row. A failed batch
// query is kept for every row, so each denies without a live query.
func (s *Transitions) primeType(
	ctx context.Context, typ string, page *pageOfType, batch BatchGraphLookup,
) (traversals map[string]edgeTraversal, counts map[entity.Ref]primedCounts) {
	traversing, counting := s.typeWhens(typ)
	if len(traversing) > 0 && s.traversals != nil {
		traversals = make(map[string]edgeTraversal, len(page.ids))
		bound, err := s.traversals.Bind(ctx, typ, page.ids, traversing...)
		if err != nil {
			slog.WarnContext(ctx, "transitions: priming related() failed", "type", typ, "err", err)
		}
		for _, id := range page.ids {
			traversals[id] = edgeTraversal{err: err}
			if err == nil {
				traversals[id] = edgeTraversal{fn: bound(id)}
			}
		}
	}
	if !counting || batch == nil {
		return traversals, nil
	}
	got, err := batch.OutgoingCountsBatch(ctx, page.rows)
	if err != nil {
		slog.WarnContext(ctx, "transitions: priming edge counts failed", "type", typ, "err", err)
	}
	counts = make(map[entity.Ref]primedCounts, len(page.rows))
	for _, ref := range page.rows {
		counts[ref] = primedCounts{counts: got[ref], err: err}
	}
	return traversals, counts
}

// typeWhens returns the traversing `when:`s of the machines on entityType,
// and whether any `when:` there calls has_relation or count_relations.
func (s *Transitions) typeWhens(entityType string) (traversing []*predicate.Program, counting bool) {
	for _, machine := range s.propType[entityType] {
		s.machines[machine].eachBranch(func(_ string, b headlessBranch) {
			if b.when == nil {
				return
			}
			if len(b.when.Traversals()) > 0 {
				traversing = append(traversing, b.when)
			}
			fns := b.when.Functions()
			if slices.Contains(fns, "has_relation") || slices.Contains(fns, "count_relations") {
				counting = true
			}
		})
	}
	return traversing, counting
}

// primed returns the page's answers for e, if the page primed them. Every
// face of an id shares the id's `related(...)` answer, because a traversal
// follows identity edges only. The edge counts are per face: each row counts
// its own content edges.
func (s *Transitions) primed(ctx context.Context, e *entity.Entity) primedRow {
	memo, ok := ctx.Value(primeMemoKey{s: s}).(*primeMemo)
	if !ok {
		return primedRow{}
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	var row primedRow
	row.traversal, row.hasTraversal = memo.traversals[e.Type][e.ID]
	row.counts, row.hasCounts = memo.counts[e.Type][e.Ref()]
	return row
}

// primedCounts is a [GraphLookup] that answers one row from the page's
// primed counts, or with the error the page's count query returned.
type primedCounts struct {
	counts map[string]int
	err    error
}

func (c primedCounts) OutgoingCounts(context.Context, entity.Ref) (map[string]int, error) {
	if c.err != nil {
		return nil, c.err
	}
	if c.counts == nil {
		return map[string]int{}, nil
	}
	return c.counts, nil
}
