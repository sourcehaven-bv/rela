// Package syncmerge is the pure three-way merge behind Lua rela.sync.merge
// (TKT-SM20FG). A sync connector reads three states of one entity: base (as
// of its last sync, the version tagged sync/<system>), ours (rela now) and
// theirs (the other system now). Merge classifies each synced field:
//
//   - ours equals theirs: unchanged;
//   - base equals ours: only they changed, write theirs into rela;
//   - base equals theirs: only we changed, push ours to them;
//   - otherwise both changed: a conflict, resolved by neither.
//
// A rows field with a base and valid, unique row keys on every side merges
// per row by the same rules; a row conflict leaves each side its own
// version of that row while the other rows merge. The connector supplies
// the theirs row keys.
//
// Without a base every differing field is a conflict and BaseUnknown is
// set. Equality is per property type (see [Equal]), so a value that differs
// only in form (an integer as 3 or "3", a date with a midnight time) is not
// a change and stops echoing between the systems.
//
// No I/O; the package only reads the metamodel to type the fields.
package syncmerge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// ContentField is the field name that means the entity body.
const ContentField = "content"

// Kind is how a field compares and canonicalizes.
type Kind int

// Field kinds.
const (
	KindString Kind = iota
	KindEnum
	KindInteger
	KindBoolean
	KindDate
	KindDatetime
	KindExternalRef
	KindContent
	// KindDecimal is a decimal property. Its stored form is decimal text
	// (see [metamodel.PropertyTypeDecimal]).
	KindDecimal
	// KindRows is a rows property: a list of flat rows, merged by row key
	// (see [metamodel.RowKeyField]).
	KindRows
)

// Field is one synced field.
type Field struct {
	Name   string
	Kind   Kind
	List   bool
	Values []string // enum values
	Format string   // date/datetime layout for written values
	// Cells types the declared cells of a [KindRows] field.
	Cells map[string]Field
}

// ErrField reports a field the merge refuses: undeclared, unsupported, or
// a value that cannot be coerced.
var ErrField = errors.New("syncmerge")

// emptyMarker is the type of [Empty].
type emptyMarker struct{}

// Empty is a theirs value meaning "they cleared it". An absent theirs key
// means "not reported" and the field is skipped.
var Empty any = emptyMarker{}

// FieldsFor types names against entityType. It refuses an undeclared name,
// a file or computed property, and "content" when the type declares a
// property named content.
func FieldsFor(m *metamodel.Metamodel, entityType string, names []string) ([]Field, error) {
	def, ok := m.GetEntityDef(entityType)
	if !ok {
		return nil, fmt.Errorf("%w: unknown entity type %q", ErrField, entityType)
	}
	props := def.PropertyDefs()
	out := make([]Field, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			return nil, fmt.Errorf("%w: field %q named twice", ErrField, name)
		}
		seen[name] = true
		pd, declared := props[name]
		if name == ContentField {
			if declared {
				return nil, fmt.Errorf("%w: type %q declares a property named content, so the body cannot be synced",
					ErrField, entityType)
			}
			out = append(out, Field{Name: name, Kind: KindContent})
			continue
		}
		if !declared {
			return nil, fmt.Errorf("%w: field %q is not declared on type %q", ErrField, name, entityType)
		}
		f, err := fieldFor(m, name, &pd)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

// FieldsForRelation types names against the meta of relation type relType,
// as [FieldsFor] does for an entity type. "content" is the relation body
// and is allowed only when the type declares `content: true`.
func FieldsForRelation(m *metamodel.Metamodel, relType string, names []string) ([]Field, error) {
	def, ok := m.GetRelationDef(relType)
	if !ok {
		return nil, fmt.Errorf("%w: unknown relation type %q", ErrField, relType)
	}
	out := make([]Field, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		if seen[name] {
			return nil, fmt.Errorf("%w: field %q named twice", ErrField, name)
		}
		seen[name] = true
		if name == ContentField {
			if !def.Content {
				return nil, fmt.Errorf("%w: relation type %q has no body", ErrField, relType)
			}
			out = append(out, Field{Name: name, Kind: KindContent})
			continue
		}
		pd, declared := def.Properties[name]
		if !declared {
			return nil, fmt.Errorf("%w: field %q is not declared on relation type %q", ErrField, name, relType)
		}
		f, err := fieldFor(m, name, &pd)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func fieldFor(m *metamodel.Metamodel, name string, pd *metamodel.PropertyDef) (Field, error) {
	f := Field{Name: name, List: pd.List, Format: pd.GetDateFormat()}
	if pd.Computed != "" {
		return f, fmt.Errorf("%w: field %q is computed", ErrField, name)
	}
	if pd.Rollup != nil {
		return f, fmt.Errorf("%w: field %q is a roll-up", ErrField, name)
	}
	if pd.Sequence != nil {
		return f, fmt.Errorf("%w: field %q is a sequence", ErrField, name)
	}
	switch pd.Type {
	case metamodel.PropertyTypeString, metamodel.PropertyTypeRrule, "":
		f.Kind = KindString
	case metamodel.PropertyTypeInteger:
		f.Kind = KindInteger
	case metamodel.PropertyTypeDecimal:
		f.Kind = KindDecimal
	case metamodel.PropertyTypeBoolean:
		f.Kind = KindBoolean
	case metamodel.PropertyTypeDate:
		f.Kind = KindDate
	case metamodel.PropertyTypeDatetime:
		f.Kind = KindDatetime
	case metamodel.PropertyTypeExternalRef:
		f.Kind = KindExternalRef
	case metamodel.PropertyTypeFile:
		return f, fmt.Errorf("%w: field %q is a file property", ErrField, name)
	case metamodel.PropertyTypeRows:
		return rowsField(m, f, pd)
	case metamodel.PropertyTypeEnum:
		f.Kind, f.Values = KindEnum, pd.Values
	default:
		f.Kind = KindString
		if ct, ok := m.Types[pd.Type]; ok && len(ct.Values) > 0 {
			f.Kind, f.Values = KindEnum, ct.Values
		}
	}
	if len(pd.Values) > 0 {
		f.Kind, f.Values = KindEnum, pd.Values
	}
	return f, nil
}

// Canonical coerces v to f's stored form, or fails when v does not fit.
// nil is nil.
func Canonical(f Field, v any) (any, error) {
	if v == nil || v == Empty {
		return nil, nil //nolint:nilnil // nil is the canonical form of "no value"
	}
	if f.Kind == KindRows {
		return canonicalRows(f, v)
	}
	if f.List {
		return canonicalList(f, v)
	}
	switch f.Kind {
	case KindContent:
		s, ok := v.(string)
		if !ok {
			return nil, fmt.Errorf("%w: content must be a string, got %T", ErrField, v)
		}
		return normalizeContent(s), nil
	case KindInteger:
		n, err := metamodel.ParseIntegerValue(v)
		if err != nil {
			return nil, fmt.Errorf("%w: field %q: %w", ErrField, f.Name, err)
		}
		return int64(n), nil
	case KindDecimal:
		text, err := metamodel.DecimalText(v)
		if err != nil {
			return nil, fmt.Errorf("%w: field %q: %w", ErrField, f.Name, err)
		}
		return text, nil
	case KindBoolean:
		switch b := v.(type) {
		case bool:
			return b, nil
		case string:
			if p, err := strconv.ParseBool(b); err == nil {
				return p, nil
			}
		}
		return nil, fmt.Errorf("%w: field %q: %v is not a boolean", ErrField, f.Name, v)
	case KindDate, KindDatetime:
		t, err := asTime(v)
		if err != nil {
			return nil, fmt.Errorf("%w: field %q: %w", ErrField, f.Name, err)
		}
		layout := f.Format
		if layout == "" {
			layout = metamodel.DefaultDateFormat
		}
		if f.Kind == KindDatetime {
			t = t.UTC()
		}
		return t.Format(layout), nil
	case KindEnum:
		s := scalarString(v)
		if !slices.Contains(f.Values, s) {
			return nil, fmt.Errorf("%w: field %q: %q is not one of %v", ErrField, f.Name, s, f.Values)
		}
		return s, nil
	case KindExternalRef:
		r, err := metamodel.ParseExternalRef(v)
		if err != nil {
			return nil, fmt.Errorf("%w: field %q: %w", ErrField, f.Name, err)
		}
		return r.Map(), nil
	default:
		return scalarString(v), nil
	}
}

// canonicalList is [Canonical] for a list field: each item canonicalized.
func canonicalList(f Field, v any) (any, error) {
	items, ok := asList(v)
	if !ok {
		return nil, fmt.Errorf("%w: field %q: want a list, got %T", ErrField, f.Name, v)
	}
	out := make([]any, 0, len(items))
	el := f
	el.List = false
	for _, it := range items {
		c, err := Canonical(el, it)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// Equal compares two values of f by meaning: both empty are equal; strings
// exactly; integers and decimals numerically; dates by calendar day;
// datetimes by instant; lists as multisets; keyed rows as a set, other rows
// in order; refs by id; the body after CRLF and trailing whitespace
// normalization. A value that does not fit f compares by its
// string form.
func Equal(f Field, a, b any) bool {
	ea, eb := isEmptyOf(f, a), isEmptyOf(f, b)
	if ea || eb {
		return ea && eb
	}
	if f.Kind == KindRows {
		return rowsEqual(f, a, b)
	}
	if f.List {
		la, oka := asList(a)
		lb, okb := asList(b)
		if !oka || !okb || len(la) != len(lb) {
			return false
		}
		el := f
		el.List = false
		ka, kb := make([]string, len(la)), make([]string, len(lb))
		for i := range la {
			ka[i] = key(el, la[i])
			kb[i] = key(el, lb[i])
		}
		slices.Sort(ka)
		slices.Sort(kb)
		return slices.Equal(ka, kb)
	}
	return key(f, a) == key(f, b)
}

// Digest returns a digest of v's comparison form under f: two values have
// the same digest exactly when [Equal] holds for them, except that a value
// that is not a list never equals a list. An empty value has the empty
// digest. A caller stores it as a merge base without storing the value.
func Digest(f Field, v any) string {
	if isEmptyOf(f, v) {
		return ""
	}
	var text string
	if f.Kind == KindRows {
		text = rowsDigestText(f, v)
	} else if l, ok := asList(v); ok && f.List {
		el := f
		el.List = false
		keys := make([]string, len(l))
		for i, item := range l {
			keys[i] = key(el, item)
		}
		slices.Sort(keys)
		var b strings.Builder
		b.WriteString("l:")
		for _, k := range keys {
			b.WriteString(strconv.Itoa(len(k)))
			b.WriteByte(':')
			b.WriteString(k)
		}
		text = b.String()
	} else {
		text = "1:" + key(f, v)
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
}

// key is v's comparison form under f.
func key(f Field, v any) string {
	switch f.Kind {
	case KindContent:
		return "c:" + normalizeContent(scalarString(v))
	case KindDate:
		if t, err := asTime(v); err == nil {
			return "d:" + t.Format("2006-01-02")
		}
	case KindDatetime:
		if t, err := asTime(v); err == nil {
			return "t:" + t.UTC().Format(time.RFC3339Nano)
		}
	case KindExternalRef:
		if id, ok := metamodel.ExternalRefID(v); ok {
			return "r:" + id
		}
	case KindDecimal:
		if r, _, err := metamodel.ParseDecimal(v); err == nil {
			return "n:" + r.RatString()
		}
	default:
		if c, err := Canonical(f, v); err == nil {
			return fmt.Sprintf("v:%T:%v", c, c)
		}
	}
	return "s:" + scalarString(v)
}

// isEmptyOf is [isEmpty], and for a rows field also a list of no rows in
// any form [metamodel.RowsOf] reads, such as an empty Lua table.
func isEmptyOf(f Field, v any) bool {
	if f.Kind == KindRows {
		if rs, ok := metamodel.RowsOf(v); ok && len(rs) == 0 {
			return true
		}
	}
	return isEmpty(v)
}

func isEmpty(v any) bool {
	return v == Empty || metamodel.IsEmptyValue(v)
}

func normalizeContent(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n \t")
}

func asList(v any) ([]any, bool) {
	switch l := v.(type) {
	case []any:
		return l, true
	case []string:
		out := make([]any, len(l))
		for i, s := range l {
			out[i] = s
		}
		return out, true
	}
	return nil, false
}

func asTime(v any) (time.Time, error) {
	switch t := v.(type) {
	case time.Time:
		return t, nil
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"} {
			if p, err := time.Parse(layout, t); err == nil {
				return p, nil
			}
		}
	}
	return time.Time{}, fmt.Errorf("%v is not a date", v)
}

func scalarString(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}
