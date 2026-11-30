package metamodel

import (
	"fmt"
	"slices"
)

// RowRef names one rows property that declares `refs:` and the relation its
// references derive (TKT-9KSM2MR).
type RowRef struct {
	// Owner is the entity type that declares the property.
	Owner string
	// Property is the rows property.
	Property string
	// Relation is the row-derived relation type.
	Relation string
	// Target is the one entity type the relation leads to.
	Target string
	// Fields are the ref fields that map to Relation, sorted.
	Fields []string
}

// RowRefsOf returns the row refs that entityType declares, one per
// (property, relation), sorted by property then relation.
func (m *Metamodel) RowRefsOf(entityType string) []RowRef {
	def, ok := m.Entities[entityType]
	if !ok {
		return nil
	}
	var out []RowRef
	for _, prop := range sortedPropNames(def.Properties) {
		out = append(out, rowRefsOfProp(m, entityType, prop, def.Properties[prop])...)
	}
	return out
}

// RowRefTargets returns the distinct non-empty string ids in the ref fields
// of a rows value, in first-seen order. A cell that is not a string is
// skipped; validation reports it.
func RowRefTargets(val any, fields []string) []string {
	rows, ok := RowsOf(val)
	if !ok {
		return nil
	}
	var out []string
	for _, row := range rows {
		for _, f := range fields {
			id, isText := row[f].(string)
			if isText && id != "" && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

func rowRefsOfProp(m *Metamodel, owner, prop string, p PropertyDef) []RowRef {
	if p.Type != PropertyTypeRows || p.Rows == nil || len(p.Rows.Refs) == 0 {
		return nil
	}
	byRel := map[string][]string{}
	for field, rel := range p.Rows.Refs {
		byRel[rel] = append(byRel[rel], field)
	}
	out := make([]RowRef, 0, len(byRel))
	for _, rel := range slices.Sorted(mapKeys(byRel)) {
		fields := byRel[rel]
		slices.Sort(fields)
		var target string
		if def, ok := m.Relations[rel]; ok && len(def.To) == 1 {
			target = def.To[0]
		}
		out = append(out, RowRef{Owner: owner, Property: prop, Relation: rel, Target: target, Fields: fields})
	}
	return out
}

// validateRowRefs checks every `refs:` block: the field is a declared string
// field, and the relation exists, leads from the owner to exactly one type,
// is a plain identity edge, and is derived by this property only.
func validateRowRefs(m *Metamodel) []string {
	var errs []string
	usedBy := map[string]string{}
	for _, owner := range slices.Sorted(mapKeys(m.Entities)) {
		props := m.Entities[owner].Properties
		for _, prop := range sortedPropNames(props) {
			p := props[prop]
			if p.Type != PropertyTypeRows || p.Rows == nil {
				continue
			}
			for _, field := range slices.Sorted(mapKeys(p.Rows.Refs)) {
				at := fmt.Sprintf("%s.%s.rows.refs.%s", owner, prop, field)
				rel := p.Rows.Refs[field]
				errs = append(errs, validateRowRef(m, at, owner, field, rel, p.Rows)...)
				here := owner + "." + prop
				if prev, dup := usedBy[rel]; dup && prev != here {
					errs = append(errs, fmt.Sprintf("%s: relation %q is already derived by %s", at, rel, prev))
				}
				usedBy[rel] = here
			}
		}
	}
	return errs
}

func validateRowRef(m *Metamodel, at, owner, field, rel string, d *RowsDef) []string {
	var errs []string
	fd, ok := d.Fields[field]
	switch {
	case !ok:
		errs = append(errs, at+": not a declared field")
	case fd.Type != PropertyTypeString:
		errs = append(errs, at+": a ref field must have type string")
	}
	def, ok := m.Relations[rel]
	if !ok {
		return append(errs, fmt.Sprintf("%s: unknown relation %q", at, rel))
	}
	if !slices.Contains(def.From, owner) {
		errs = append(errs, fmt.Sprintf("%s: relation %q does not lead from %q", at, rel, owner))
	}
	if len(def.To) != 1 {
		errs = append(errs, fmt.Sprintf("%s: relation %q must lead to exactly one entity type", at, rel))
	}
	if def.Symmetric || def.Owning || def.Within != "" || def.Scope == ScopeContent ||
		def.Inverse != nil || len(def.Properties) > 0 || def.Orderable != OrderableNone {

		errs = append(errs, fmt.Sprintf("%s: relation %q must be a plain edge: no symmetric, owning, "+
			"within, content scope, inverse, properties or orderable", at, rel))
	}
	return errs
}

func sortedPropNames(props map[string]PropertyDef) []string {
	return slices.Sorted(mapKeys(props))
}

func mapKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}
