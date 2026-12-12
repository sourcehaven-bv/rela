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
// the outgoing edge counts of every id in one store query. Ids with no
// outgoing edge may be absent from the result.
type BatchGraphLookup interface {
	OutgoingCountsBatch(ctx context.Context, fromIDs []string) (map[string]map[string]int, error)
}

// primeMemoKey keys the memo by the [Transitions] that built it, so a ctx
// primed under one compiled snapshot is never read by another.
type primeMemoKey struct{ s *Transitions }

// primeMemo holds, per type and id, the page's answers for one read
// operation: the bound `related(...)` and the outgoing edge counts.
type primeMemo struct {
	mu   sync.Mutex
	rows map[string]map[string]primedRow
}

type primedRow struct {
	traversal    edgeTraversal
	hasTraversal bool
	counts       map[string]int
	hasCounts    bool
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
	idsByType := map[string][]string{}
	seen := map[[2]string]bool{}
	for _, e := range rows {
		if e == nil || e.ID == "" || len(s.propType[e.Type]) == 0 || seen[[2]string{e.Type, e.ID}] {
			continue
		}
		seen[[2]string{e.Type, e.ID}] = true
		idsByType[e.Type] = append(idsByType[e.Type], e.ID)
	}
	key := primeMemoKey{s: s}
	memo, ok := ctx.Value(key).(*primeMemo)
	if !ok {
		memo = &primeMemo{rows: map[string]map[string]primedRow{}}
		ctx = context.WithValue(ctx, key, memo)
	}
	for typ, ids := range idsByType {
		answers := s.primeType(ctx, typ, ids, batch)
		memo.mu.Lock()
		if memo.rows[typ] == nil {
			memo.rows[typ] = map[string]primedRow{}
		}
		maps.Copy(memo.rows[typ], answers)
		memo.mu.Unlock()
	}
	return ctx
}

// primeType answers one type's page of ids: its `related(...)` with one
// bind, and its edge counts with one batch query when batch is set.
func (s *Transitions) primeType(
	ctx context.Context, typ string, ids []string, batch BatchGraphLookup,
) map[string]primedRow {
	answers := make(map[string]primedRow, len(ids))
	traversing, counting := s.typeWhens(typ)
	if len(traversing) > 0 && s.traversals != nil {
		bound, err := s.traversals.Bind(ctx, typ, ids, traversing...)
		if err != nil {
			slog.WarnContext(ctx, "transitions: priming related() failed", "type", typ, "err", err)
		}
		for _, id := range ids {
			row := answers[id]
			row.hasTraversal = true
			row.traversal = edgeTraversal{err: err}
			if err == nil {
				row.traversal = edgeTraversal{fn: bound(id)}
			}
			answers[id] = row
		}
	}
	if !counting || batch == nil {
		return answers
	}
	counts, err := batch.OutgoingCountsBatch(ctx, ids)
	if err != nil {
		slog.WarnContext(ctx, "transitions: priming edge counts failed", "type", typ, "err", err)
		return answers
	}
	for _, id := range ids {
		row := answers[id]
		row.counts, row.hasCounts = counts[id], true
		answers[id] = row
	}
	return answers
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

// primed returns the page's answers for e, if the page primed it. Every face
// of an id shares the id's answers.
func (s *Transitions) primed(ctx context.Context, e *entity.Entity) (primedRow, bool) {
	memo, ok := ctx.Value(primeMemoKey{s: s}).(*primeMemo)
	if !ok {
		return primedRow{}, false
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	row, ok := memo.rows[e.Type][e.ID]
	return row, ok
}

// primedCounts is a [GraphLookup] that answers one row from the page's
// primed counts.
type primedCounts map[string]int

func (c primedCounts) OutgoingCounts(context.Context, string) map[string]int {
	if c == nil {
		return map[string]int{}
	}
	return c
}
