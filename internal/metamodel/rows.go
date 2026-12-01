package metamodel

import (
	"fmt"
	"reflect"
	"slices"
	"time"
)

// PropertyTypeRows is a property that holds a bounded, ordered list of flat
// typed rows stored on the entity itself (TKT-0VGEGH3). Its shape is declared
// in [PropertyDef.Rows].
const PropertyTypeRows = "rows"

// ValidationErrorRowsShape reports a rows value whose structure breaks the
// declaration: not a list, a row that is not an object, more rows than
// `max`, an undeclared field, or a cell holding a list or object. It is HARD,
// because the `max` bound and the flat shape are what keep a rows value
// small and readable by every consumer. A wrong cell value is soft, as for
// any other property.
const ValidationErrorRowsShape ValidationErrorType = "invalid_rows"

// RowsMaxLimit is the largest `max` a rows property may declare. Every change
// rewrites the whole entity, so rows are for short lists; unbounded data
// belongs in a record type.
const RowsMaxLimit = 1000

// RowsFieldLimit is the most fields a rows property may declare.
const RowsFieldLimit = 50

// rowsReservedFields are field names kept for later row features: `key` for
// stable row keys.
var rowsReservedFields = []string{"key"}

// RowsDef is the `rows:` block of a property of type rows.
type RowsDef struct {
	// Max is the most rows the value may hold, from 1 to [RowsMaxLimit].
	Max int `yaml:"max" json:"max"`
	// Fields are the typed cells of a row. A field follows the record field
	// rules: a scalar built-in or an enum, not a list, computed, rollup or
	// unique.
	Fields map[string]PropertyDef `yaml:"fields" json:"fields"`
	// Refs maps a string field to a relation type: its cells hold entity
	// ids, and the entity manager keeps one edge of that type from the
	// owner to each distinct id (TKT-9KSM2MR). See rowrefs.go.
	Refs map[string]string `yaml:"refs,omitempty" json:"refs,omitempty"`
}

// FieldNames returns the declared field names, sorted.
func (d RowsDef) FieldNames() []string {
	names := make([]string, 0, len(d.Fields))
	for k := range d.Fields {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

func validateRowsOptions(schemaName, propName string, p PropertyDef, m *Metamodel, onEntity bool) []string {
	at := fmt.Sprintf("%s: property %q", schemaName, propName)
	if p.Type != PropertyTypeRows {
		if p.Rows != nil {
			return []string{at + ": 'rows' is only valid on type \"rows\""}
		}
		return nil
	}
	if !onEntity {
		return []string{at + ": type \"rows\" is only supported on entity properties"}
	}
	if p.Rows == nil {
		return []string{at + ": type \"rows\" needs a 'rows' block with max and fields"}
	}
	var errs []string
	if p.List || p.Unique || p.Computed != "" || p.Rollup != nil || p.Default != "" || p.Display != nil ||
		p.Min != nil || p.Max != nil || p.Scale != nil || len(p.Values) > 0 {

		errs = append(errs, at+": a rows property takes only label, description, required and rows")
	}
	if p.Rows.Max < 1 || p.Rows.Max > RowsMaxLimit {
		errs = append(errs, fmt.Sprintf("%s: rows.max must be between 1 and %d", at, RowsMaxLimit))
	}
	if len(p.Rows.Fields) == 0 {
		errs = append(errs, at+": rows.fields needs at least one field")
	}
	if len(p.Rows.Fields) > RowsFieldLimit {
		errs = append(errs, fmt.Sprintf("%s: rows.fields has more than %d fields", at, RowsFieldLimit))
	}
	for _, name := range p.Rows.FieldNames() {
		fieldAt := fmt.Sprintf("%s.rows.fields.%s", schemaName+"."+propName, name)
		if slices.Contains(rowsReservedFields, name) {
			errs = append(errs, fmt.Sprintf("%s: %q is reserved", fieldAt, name))
			continue
		}
		errs = append(errs, validateRecordField(m, fieldAt, name, p.Rows.Fields[name])...)
	}
	return errs
}

// validateRowsValue checks a rows value. Structure errors are hard
// ([ValidationErrorRowsShape]); cell errors come from the per-type check and
// stay soft. The row index and field go in the message, so Property stays the
// property name.
func (v Validator) validateRowsValue(propName string, propDef *PropertyDef, val any) *ValidationError {
	shape := func(row int, field, format string, args ...any) *ValidationError {
		msg := fmt.Sprintf(format, args...)
		return &ValidationError{
			Type: ValidationErrorRowsShape, Property: propName, Message: msg, Row: row, RowField: field,
		}
	}
	if propDef.Rows == nil {
		return shape(0, "", "Property has no rows declaration")
	}
	rows, ok := RowsOf(val)
	if !ok {
		return shape(0, "", "Must be a list of rows")
	}
	if len(rows) > propDef.Rows.Max {
		return shape(0, "", "Too many rows (at most %d allowed)", propDef.Rows.Max)
	}
	for i, row := range rows {
		if row == nil {
			return shape(i+1, "", "Row %d must be an object with text field names", i+1)
		}
		for _, name := range sortedKeys(row) {
			if _, declared := propDef.Rows.Fields[name]; !declared {
				return shape(i+1, "", "Row %d has an unknown field %q", i+1, name)
			}
			if !isScalarCell(row[name]) {
				return shape(i+1, name, "Row %d field %q must be a single value", i+1, name)
			}
		}
	}
	for i, row := range rows {
		for _, name := range propDef.Rows.FieldNames() {
			fd := propDef.Rows.Fields[name]
			cell, present := row[name]
			if !present || IsEmptyValue(cell) {
				if fd.Required {
					return &ValidationError{Type: ValidationErrorRequired, Property: propName,
						Message: fmt.Sprintf("Row %d: %s is required", i+1, name), Row: i + 1, RowField: name}
				}
				continue
			}
			if err := v.validatePropertyValue(propName, &fd, canonicalCell(fd, cell)); err != nil {
				err.Message = fmt.Sprintf("Row %d: %s: %s", i+1, name, err.Message)
				err.Row, err.RowField = i+1, name
				return err
			}
		}
	}
	return nil
}

// RowsOf returns the rows of a rows value. A row that is not an object with
// string keys comes back as nil. ok is false when the value is not a list. An empty object
// counts as an empty list, because Lua turns an empty table into one.
func RowsOf(val any) (rows []map[string]any, ok bool) {
	switch t := val.(type) {
	case nil:
		return nil, true
	case []any:
		rows = make([]map[string]any, len(t))
		for i, item := range t {
			rows[i] = rowObject(item)
		}
		return rows, true
	case []map[string]any:
		return t, true
	case map[string]any:
		return nil, len(t) == 0
	}
	return nil, false
}

// CanonicalRows returns val with date and datetime cells as strings and
// decimal cells as decimal strings, so every backend stores and compares the
// same value. A value that is not a valid rows value is returned unchanged;
// validation reports it.
func CanonicalRows(propDef PropertyDef, val any) any {
	if propDef.Rows == nil {
		return val
	}
	rows, ok := RowsOf(val)
	if !ok {
		return val
	}
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			return val
		}
		c := make(map[string]any, len(row))
		for name, cell := range row {
			c[name] = canonicalCell(propDef.Rows.Fields[name], cell)
		}
		out = append(out, c)
	}
	return out
}

func canonicalCell(fd PropertyDef, cell any) any {
	switch fd.Type {
	case PropertyTypeDate:
		if t, ok := cell.(time.Time); ok {
			return t.Format(fd.GetDateFormat())
		}
	case PropertyTypeDatetime:
		if t, ok := cell.(time.Time); ok {
			return t.UTC().Format(fd.GetDateFormat())
		}
	case PropertyTypeDecimal:
		if _, isText := cell.(string); !isText {
			if s, err := DecimalText(cell); err == nil {
				return s
			}
		}
	}
	return cell
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// rowObject returns item as a row, or nil when it is not an object with
// string keys. A map[any]any comes from some YAML and Lua decoders.
func rowObject(item any) map[string]any {
	if m, ok := stringKeyedMap(item); ok {
		return m
	}
	generic, ok := item.(map[any]any)
	if !ok {
		return nil
	}
	out := make(map[string]any, len(generic))
	for k, v := range generic {
		name, isString := k.(string)
		if !isString {
			return nil
		}
		out[name] = v
	}
	return out
}

// isScalarCell reports whether a cell holds one value: a bool, string,
// number or time.Time. It is an allowlist, so a new Go shape is refused.
func isScalarCell(cell any) bool {
	if cell == nil {
		return true
	}
	if _, isTime := cell.(time.Time); isTime {
		return true
	}
	switch reflect.TypeOf(cell).Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}
