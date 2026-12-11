package dataentryconfig

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// Grid is a spreadsheet-style editor over a mutable record type: one column
// per day of a week, one row per owner or per value of a record field. Each
// cell sums Value over the rows of its owner, row value and day.
//
// The columns are the seven days of one week, as UTC dates.
type Grid struct {
	// Title is the heading. Defaults to the config key.
	Title string `yaml:"title,omitempty" json:"title,omitempty"`
	// Records names a record type with `mutable: true`. Required.
	Records string `yaml:"records" json:"records"`
	// Value names the integer or decimal field a cell sums and edits.
	// Required.
	Value string `yaml:"value" json:"value"`
	// Owners names a list whose entity type owns the record type. The rows
	// of the grid belong to the entities of that list. Required.
	Owners string `yaml:"owners" json:"owners"`
	// RowField names a string or enum field of the record type. Set, the
	// grid shows one owner at a time and a row per value of the field.
	// Empty, the grid shows a row per owner.
	RowField string `yaml:"row_field,omitempty" json:"row_field,omitempty"`
}

// validateGrids checks each grid against the metamodel and the lists.
func validateGrids(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string
	for _, id := range slices.Sorted(maps.Keys(cfg.Grids)) {
		g := cfg.Grids[id]
		bad := func(format string, a ...any) {
			errs = append(errs, fmt.Sprintf("grid %q: ", id)+fmt.Sprintf(format, a...))
		}
		d, ok := meta.Records[g.Records]
		if !ok {
			bad("records names unknown record type %q", g.Records)
			continue
		}
		if !d.Mutable {
			bad("record type %q is not mutable", g.Records)
		}
		if p, ok := d.Fields[g.Value]; !ok || !metamodel.IsNumericType(p.Type) {
			bad("value %q is not an integer or decimal field of %s", g.Value, g.Records)
		}
		if l, ok := cfg.Lists[g.Owners]; !ok {
			bad("owners names unknown list %q", g.Owners)
		} else if !l.IsMultiType() && l.EntityType != d.Owner {
			bad("owners list %q lists %s, but %s rows belong to %s", g.Owners, l.EntityType, g.Records, d.Owner)
		}
		if g.RowField != "" {
			p, ok := d.Fields[g.RowField]
			if !ok || !isTextOrEnum(meta, p) {
				bad("row_field %q is not a string or enum field of %s", g.RowField, g.Records)
			} else if p.Required {
				bad("row_field %q is required; a cell in the no-value row could not be saved", g.RowField)
			}
		}
		for _, f := range slices.Sorted(maps.Keys(d.Fields)) {
			if d.Fields[f].Required && f != g.Value && f != g.RowField {
				bad("%s requires field %q, which a grid cell cannot fill", g.Records, f)
			}
		}
	}
	return errs
}

// isTextOrEnum reports whether p is a string or an enum record field.
func isTextOrEnum(meta *metamodel.Metamodel, p metamodel.PropertyDef) bool {
	switch p.Type {
	case metamodel.PropertyTypeString:
		return true
	case metamodel.PropertyTypeInteger, metamodel.PropertyTypeDecimal, metamodel.PropertyTypeDate,
		metamodel.PropertyTypeDatetime, metamodel.PropertyTypeBoolean:
		return false
	}
	return meta.RecordFieldTypeAllowed(p)
}
