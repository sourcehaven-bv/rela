package validationgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/store"
	"github.com/Sourcehaven-BV/rela/internal/validation"
)

type headerReader interface {
	ResolveIDsStrict(context.Context, []string) (map[string]store.EntityHeader, error)
}

type constraint struct {
	typ     string
	dir     validation.Direction
	resolve bool
}

type ruleGraph struct {
	reader   Reader
	headers  headerReader
	subjects map[string][]entity.Ref
	results  map[constraint]map[entity.Ref][]validation.Related
}

// ForCandidates returns a lazy graph for one rule evaluation. Its lifetime
// ends with the rule, including the reader's principal and world.
func (g *Graph) ForCandidates(rows []*entity.Entity) validation.Graph {
	headers, ok := g.r.(headerReader)
	if !ok || len(rows) == 0 {
		return g
	}
	subjects := make(map[string][]entity.Ref, len(rows))
	for _, e := range rows {
		refs := subjects[e.ID]
		if !slices.Contains(refs, e.Ref()) {
			subjects[e.ID] = append(refs, e.Ref())
		}
	}
	return &ruleGraph{reader: g.r, headers: headers, subjects: subjects,
		results: make(map[constraint]map[entity.Ref][]validation.Related)}
}

func (b *ruleGraph) RelatedEntities(
	ctx context.Context, subject entity.Ref, typ string, dir validation.Direction, resolve bool,
) ([]validation.Related, error) {
	c := constraint{typ, dir, resolve}
	if b.results[c] == nil {
		rows, err := b.load(ctx, c)
		if err != nil {
			return nil, err
		}
		b.results[c] = rows
	}
	return b.results[c][subject], nil
}

func (b *ruleGraph) load(ctx context.Context, c constraint) (map[entity.Ref][]validation.Related, error) {
	q := store.RelationQuery{EntityIDs: slices.Sorted(maps.Keys(b.subjects)), Type: c.typ,
		Direction: directionOf(c.dir)}
	rows := make(map[entity.Ref][]validation.Related)
	ids := make(map[string]struct{})
	for rel, err := range b.reader.ListRelationsStrict(ctx, q) {
		if err != nil {
			return nil, fmt.Errorf("listing %q relations: %w", c.typ, err)
		}
		if rel == nil {
			continue
		}
		near := rel.From
		if c.dir == validation.DirectionIncoming {
			near = rel.To
		}
		for _, ref := range b.subjects[near] {
			if c.dir != validation.DirectionIncoming && !ref.OwnsEdge(rel) {
				continue
			}
			id := farEndOf(rel, c.dir)
			rows[ref] = append(rows[ref], validation.Related{ID: id})
			if c.resolve {
				ids[id] = struct{}{}
			}
		}
	}
	if len(ids) > 0 {
		headers, err := b.headers.ResolveIDsStrict(ctx, slices.Sorted(maps.Keys(ids)))
		if err != nil {
			return nil, fmt.Errorf("resolving %q targets: %w", c.typ, err)
		}
		for _, edges := range rows {
			for i, edge := range edges {
				if h, ok := headers[edge.ID]; ok {
					edges[i] = validation.Related{ID: h.ID, Type: h.Type, Properties: h.Properties, Resolved: true}
				}
			}
		}
	}
	return rows, nil
}
