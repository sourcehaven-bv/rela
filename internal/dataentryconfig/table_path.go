package dataentryconfig

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// TablePath describes a read-only property reached through one outgoing edge.
type TablePath struct {
	Relation   string
	Target     string
	Property   string
	Definition metamodel.PropertyDef
}

// ResolveTablePath returns the zero value for local columns, including dotted keys.
// Validation and presentation share the same single-target checks.
func ResolveTablePath(meta *metamodel.Metamodel, source string, col ListColumn) (TablePath, error) {
	relation, field, ok := strings.Cut(col.Property, ".")
	if !ok {
		return TablePath{}, nil
	}
	if def, found := meta.GetEntityDef(source); found {
		if _, local := def.Properties[col.Property]; local {
			return TablePath{}, nil
		}
	}
	if col.Relation != "" || col.Direction != "" || col.Render != "" || col.Sortable || col.Face || col.Busy != "" {
		return TablePath{}, fmt.Errorf("related property %q needs a read-only property column", col.Property)
	}
	rel, found := meta.GetRelationDef(relation)
	if !found || !slices.Contains(rel.From, source) || rel.Symmetric {
		return TablePath{}, fmt.Errorf("expected an outgoing relation %q on %q", relation, source)
	}
	if rel.MaxOutgoing == nil || *rel.MaxOutgoing != 1 || len(rel.To) != 1 {
		return TablePath{}, fmt.Errorf("relation %q needs max_outgoing: 1 and one target type", relation)
	}
	target, exists := meta.GetEntityDef(rel.To[0])
	if !exists {
		return TablePath{}, fmt.Errorf("unknown target type %q", rel.To[0])
	}
	pd, exists := target.Properties[field]
	if !exists {
		return TablePath{}, fmt.Errorf("unknown property %q on %q", field, rel.To[0])
	}
	if pd.Rollup != nil {
		return TablePath{}, fmt.Errorf("related property %q cannot be a rollup", col.Property)
	}
	return TablePath{Relation: relation, Target: rel.To[0], Property: field, Definition: pd}, nil
}

func checkTablePath(meta *metamodel.Metamodel, source string, sec ViewSection, col ListColumn) error {
	path, err := ResolveTablePath(meta, source, col)
	if err != nil {
		return err
	}
	if path.Relation != "" && (sec.Display != "table" || sec.ColumnsByType != nil) {
		return fmt.Errorf("related property %q requires table columns with one row type", col.Property)
	}
	return nil
}

func checkMixedTablePaths(
	meta *metamodel.Metamodel, viewID string, view ViewConfig, index int, sec ViewSection,
) []string {
	var errs []string
	for i, col := range sec.Columns {
		if !strings.Contains(col.Property, ".") {
			continue
		}
		types := collectionTypes(view, sec.Source, meta)
		literal := func(typ string) bool {
			def, ok := meta.GetEntityDef(typ)
			if !ok {
				return false
			}
			_, ok = def.Properties[col.Property]
			return ok
		}
		if len(types) == 0 || slices.ContainsFunc(types, func(t string) bool { return !literal(t) }) {
			errs = append(errs, fmt.Sprintf("view %q: section[%d] column[%d] related property %q requires one row type",
				viewID, index, i, col.Property))
		}
	}
	return errs
}
