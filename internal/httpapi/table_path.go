package httpapi

import (
	"context"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/store"
)

// tableColumns keeps the path on the wire and gives the existing batched
// relation reader an outgoing column for each path.
func tableColumns(meta *metamodel.Metamodel, cols []ListColumn, types []string) (
	resolved []ListColumn, paths map[int]*dataentryconfig.TablePath,
) {
	if len(types) != 1 {
		return cols, nil
	}
	resolved = cols
	for i, col := range cols {
		if !strings.Contains(col.Property, ".") {
			continue
		}
		path, err := dataentryconfig.ResolveTablePath(meta, types[0], col)
		if err != nil || path.Relation == "" {
			continue
		}
		if paths == nil {
			paths = make(map[int]*dataentryconfig.TablePath)
			resolved = slices.Clone(cols)
		}
		paths[i] = &path
		resolved[i].Relation = path.Relation
		resolved[i].Direction = dataentryconfig.DirectionOutgoing
		if col.Label == "" {
			cols[i].Label = path.Definition.Label
		}
	}
	return resolved, paths
}

// singleHeader refuses ambiguous cells and never substitutes an ID for a hidden row.
func singleHeader(headers map[string]store.EntityHeader, ids []string, typ string) (store.EntityHeader, bool) {
	var result store.EntityHeader
	found := false
	for _, id := range ids {
		hd, ok := headers[id]
		if !ok || hd.Type != typ {
			continue
		}
		if found {
			return store.EntityHeader{}, false
		}
		result, found = hd, true
	}
	return result, found
}

func pathValues(ctx context.Context, h *viewsHandler, s *Schema, svc Services,
	paths map[int]*dataentryconfig.TablePath,
	targets map[string]map[int][]string, headers map[string]store.EntityHeader) map[int]map[string][]string {
	values := make(map[int]map[string][]string, len(paths))
	for ci, path := range paths {
		current := make(map[string]store.EntityHeader)
		for row, cols := range targets {
			if hd, ok := singleHeader(headers, cols[ci], path.Target); ok {
				current[row] = hd
			}
		}
		for _, step := range path.More {
			if len(current) == 0 {
				break
			}
			advanceTablePath(ctx, h, s, svc, current, step)
		}
		values[ci] = make(map[string][]string, len(current))
		for row, hd := range current {
			values[ci][row] = propertyToStrings(hd.Properties[path.Property], path.Definition.Type)
		}
	}
	return values
}

// advanceTablePath follows only visible intermediates, retaining their resolved face.
// Shared neighbors are read once and mapped back to every original row.
func advanceTablePath(ctx context.Context, h *viewsHandler, s *Schema, svc Services,
	current map[string]store.EntityHeader, step dataentryconfig.TableStep) {
	rows := make([]*entity.Entity, 0, len(current))
	seen := make(map[string]bool)
	for _, hd := range current {
		if !seen[hd.ID] {
			rows = append(rows, &entity.Entity{ID: hd.ID, Type: hd.Type, Face: hd.Face})
			seen[hd.ID] = true
		}
	}
	cols := []ListColumn{{Relation: step.Relation, Direction: dataentryconfig.DirectionOutgoing}}
	targets, ids := h.relationColumnTargets(ctx, svc, s, cols, rows)
	if len(ids) == 0 {
		clear(current)
		return
	}
	next := visibleHeaders(ctx, h.viewReader, svc, ids)
	for row, hd := range current {
		target, ok := singleHeader(next, targets[hd.ID][0], step.Target)
		if !ok {
			delete(current, row)
			continue
		}
		current[row] = target
	}
}
