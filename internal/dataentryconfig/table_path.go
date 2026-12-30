package dataentryconfig

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

type TableStep struct {
	Relation string
	Target   string
}

// TablePath describes a read-only property reached through single-target outgoing edges.
type TablePath struct {
	TableStep
	More       []TableStep
	Property   string
	Definition metamodel.PropertyDef
}

// ResolveTablePath returns the zero value for local columns, including dotted keys.
// Validation and presentation share the same single-target checks.
func ResolveTablePath(meta *metamodel.Metamodel, source string, col ListColumn) (TablePath, error) {
	if !strings.Contains(col.Property, ".") {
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
	var path TablePath
	remaining := col.Property
	for {
		step, field, err := nextTableStep(meta, source, remaining)
		if err != nil {
			return TablePath{}, err
		}
		if path.Relation == "" {
			path.TableStep = step
		} else {
			path.More = append(path.More, step)
		}
		target, exists := meta.GetEntityDef(step.Target)
		if !exists {
			return TablePath{}, fmt.Errorf("unknown target type %q", step.Target)
		}
		if pd, found := target.Properties[field]; found {
			if pd.Rollup != nil {
				return TablePath{}, fmt.Errorf("related property %q cannot be a rollup", col.Property)
			}
			path.Property, path.Definition = field, pd
			return path, nil
		}
		if !strings.Contains(field, ".") {
			return TablePath{}, fmt.Errorf("unknown property %q on %q", field, step.Target)
		}
		source, remaining = step.Target, field
	}
}

func nextTableStep(meta *metamodel.Metamodel, source, remaining string) (TableStep, string, error) {
	relation, field, _ := strings.Cut(remaining, ".")
	local, found := meta.GetRelationDef(relation)
	part, tail, more := strings.Cut(field, ".")
	if more {
		qualified := relation + "." + part
		if def, ok := meta.GetRelationDef(qualified); ok && slices.Contains(def.From, source) {
			if found && slices.Contains(local.From, source) {
				return TableStep{}, "", fmt.Errorf("ambiguous relation path %q on %q", remaining, source)
			}
			relation, field = qualified, tail
		}
	}
	step, err := tableStep(meta, source, relation)
	return step, field, err
}

func tableStep(meta *metamodel.Metamodel, source, relation string) (TableStep, error) {
	rel, found := meta.GetRelationDef(relation)
	if !found || !slices.Contains(rel.From, source) || rel.Symmetric {
		return TableStep{}, fmt.Errorf("expected an outgoing relation %q on %q", relation, source)
	}
	if rel.MaxOutgoing == nil || *rel.MaxOutgoing != 1 || len(rel.To) != 1 {
		return TableStep{}, fmt.Errorf("relation %q needs max_outgoing: 1 and one target type", relation)
	}
	return TableStep{Relation: relation, Target: rel.To[0]}, nil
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
