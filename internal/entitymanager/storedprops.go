package entitymanager

import (
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// canonicalizeStoredProps puts every property of a write in its stored form.
// A decimal that arrived as a number (JSON, Lua, YAML float) is stored as its
// decimal text (TKT-DTUAG3U); a value that is not a decimal is left for
// validation. Rows cells are put in their stored form. A date in the default
// format is stored
// as its YYYY-MM-DD UTC day (TKT-4Z2BIRG), so any write, even one that names
// other properties, also normalizes a legacy date of the entity.
func canonicalizeStoredProps(meta *metamodel.Metamodel, entityType string, props map[string]any) {
	def, ok := meta.GetEntityDef(entityType)
	if !ok {
		return
	}
	for name, pd := range def.Properties {
		if pd.Type == metamodel.PropertyTypeRows {
			if v, ok := props[name]; ok {
				props[name] = metamodel.CanonicalRows(pd, v)
			}
			continue
		}
		if pd.Type == metamodel.PropertyTypeDate {
			storeDateCanonically(pd, name, props)
			continue
		}
		if pd.Type != metamodel.PropertyTypeDecimal {
			continue
		}
		v, ok := props[name]
		if !ok {
			continue
		}
		if list, isList := v.([]any); isList {
			out := make([]any, len(list))
			for i, item := range list {
				out[i] = decimalAsText(item)
			}
			props[name] = out
			continue
		}
		props[name] = decimalAsText(v)
	}
}

func decimalAsText(v any) any {
	if _, isText := v.(string); isText || v == nil {
		return v
	}
	s, err := metamodel.DecimalText(v)
	if err != nil {
		return v
	}
	return s
}

// storeDateCanonically rewrites a date value, or each element of a list of
// them, as [metamodel.CanonicalDate] stores it.
func storeDateCanonically(pd metamodel.PropertyDef, name string, props map[string]any) {
	v, ok := props[name]
	if !ok {
		return
	}
	if list, isList := v.([]any); isList {
		out := make([]any, len(list))
		for i, item := range list {
			out[i], _ = metamodel.CanonicalDate(pd, item)
		}
		props[name] = out
		return
	}
	props[name], _ = metamodel.CanonicalDate(pd, v)
}
