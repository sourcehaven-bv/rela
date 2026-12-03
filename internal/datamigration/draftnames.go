package datamigration

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// CheckDraftNames refuses a shape whose names, types, formats or enum values
// hold a control character or a Unicode line or paragraph separator. A
// drafted migration writes these into steps and comments, and YAML reads
// each of those characters as a line break, so one could start a new step.
// Computed expressions and defaults are not checked: the draft only writes
// them through flowYAML, which escapes every YAML line break.
func CheckDraftNames(p metamodel.ShapeProjection) error {
	var names []string
	for et, es := range p.Entities {
		names = append(names, et)
		names = append(names, es.Faces...)
		names = appendPropertyNames(names, es.Properties)
	}
	for rt, rs := range p.Relations {
		names = append(names, rt, string(rs.Scope))
		names = append(names, rs.From...)
		names = append(names, rs.To...)
		names = appendPropertyNames(names, rs.Properties)
	}
	for t, vals := range p.Types {
		names = append(names, t)
		names = append(names, vals...)
	}
	for _, n := range names {
		if strings.ContainsFunc(n, breaksLine) {
			return fmt.Errorf("datamigration: name %q contains a control or line-separator character", n)
		}
	}
	return nil
}

func appendPropertyNames(names []string, props map[string]metamodel.PropertyShape) []string {
	for name, ps := range props {
		names = append(names, name, ps.Type, ps.Format, ps.System)
		names = append(names, ps.Values...)
		if ps.Rows != nil {
			names = appendPropertyNames(names, ps.Rows.Fields)
		}
	}
	return names
}

func breaksLine(r rune) bool {
	return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp)
}
