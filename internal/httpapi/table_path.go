package httpapi

import (
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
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

// targetValues never substitutes a title or ID for a missing or hidden value.
func targetValues(path *dataentryconfig.TablePath, headers map[string]store.EntityHeader, ids []string) []string {
	var values []string
	found := false
	for _, id := range ids {
		hd, ok := headers[id]
		if !ok || hd.Type != path.Target {
			continue
		}
		if found {
			return nil
		}
		found = true
		values = propertyToStrings(hd.Properties[path.Property], path.Definition.Type)
	}
	return values
}
