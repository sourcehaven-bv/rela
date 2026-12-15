package predicatefns

import (
	"slices"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
	"github.com/Sourcehaven-BV/rela/internal/propmatch"
)

// EntityRecord coerces an entity's stored property map into a
// predicate.Record whose field Values match the types EntityRecordType
// declares — the canonical entity->predicate binder shared by every
// consumer (CLI --filter, automation, validation) so binding can never
// drift from the type adapter.
//
// The declared metamodel type — not the raw Go type — drives each field:
// integer->Int, date/datetime->Date, boolean->Bool, list->List of the
// scalar, everything else->String. A missing, off-type, or unconvertible
// value binds Nil (fail-soft: permissive storage must not turn data drift
// into an Eval error). Fields whose type predicate cannot model (file,
// unknown) are omitted, matching EntityRecordType. `id` and `type` are
// always present as strings.
//
// This mirrors the affordances binder (bindings.go coerceScalar): both
// bind against the same declared types, so for the value shapes that
// reach them from markdown frontmatter (list props decode to []any) they
// agree. They are NOT yet a single implementation — affordances also
// binds current_user + the has_* host funcs on top, and its coerceList
// lacks this one's []string fast-path. Collapsing affordances onto this
// binder (keeping its extra bindings) is a tracked follow-up (RR-1NIV6A);
// until then, changes here that affect verdicts must be mirrored there.
func EntityRecord(
	meta *metamodel.Metamodel, def *metamodel.EntityDef, id, typ string, props map[string]any,
) predicate.Value {
	return entityRecord(meta, def, id, typ, props, false)
}

// entityRecord is [EntityRecord]; withRollups also binds each roll-up
// property at its declared type, matching [EntityRecordTypeWithRollups].
func entityRecord(
	meta *metamodel.Metamodel, def *metamodel.EntityDef, id, typ string, props map[string]any, withRollups bool,
) predicate.Value {
	fields := map[string]predicate.Value{
		"id":   predicate.NewString(id),
		"type": predicate.NewString(typ),
	}
	for name, prop := range def.Properties {
		p := prop
		if p.Rollup != nil && withRollups {
			p.Rollup = nil
		}
		if _, ok := ScalarTypeForProp(meta, &p); !ok {
			continue // unmodelled type: omit (matches EntityRecordType)
		}
		fields[name] = coerceProp(meta, &p, props[name])
	}
	return predicate.NewRecord(fields)
}

// coerceProp coerces one raw stored value against its declared property
// type. List properties become a List of coerced scalars.
func coerceProp(meta *metamodel.Metamodel, prop *metamodel.PropertyDef, raw any) predicate.Value {
	if prop.List {
		return coerceList(meta, prop, raw)
	}
	return coerceScalar(meta, prop, raw)
}

// OffType reports whether raw is set but not a value of prop's declared type,
// so that [EntityRecord] binds it, or an element of it, as nil. A property
// whose type predicate cannot model is never off-type.
func OffType(meta *metamodel.Metamodel, prop *metamodel.PropertyDef, raw any) bool {
	if metamodel.IsEmptyValue(raw) {
		return false
	}
	if _, ok := ScalarTypeForProp(meta, prop); !ok {
		return false
	}
	bound := coerceProp(meta, prop, raw)
	if list, ok := bound.(predicate.List); ok {
		return slices.ContainsFunc(list.Elems(), isNil)
	}
	return isNil(bound)
}

func isNil(v predicate.Value) bool {
	_, ok := v.(predicate.Nil)
	return ok
}

// coerceList binds a list property. A bare scalar reads as a one-element
// list, except an empty string, which reads as an empty list as filter's
// empty-value rule has it.
func coerceList(meta *metamodel.Metamodel, prop *metamodel.PropertyDef, raw any) predicate.Value {
	elems := []predicate.Value{}
	switch v := raw.(type) {
	case []any:
		for _, e := range v {
			elems = append(elems, coerceScalar(meta, prop, e))
		}
	case []string:
		for _, e := range v {
			elems = append(elems, coerceScalar(meta, prop, e))
		}
	case nil:
	case string:
		if v != "" {
			elems = append(elems, coerceScalar(meta, prop, v))
		}
	default:
		elems = append(elems, coerceScalar(meta, prop, raw))
	}
	return predicate.NewList(elems)
}

func coerceScalar(meta *metamodel.Metamodel, prop *metamodel.PropertyDef, raw any) predicate.Value {
	if raw == nil {
		return predicate.NewNil()
	}
	switch prop.Type {
	case metamodel.PropertyTypeInteger:
		return coerceInt(raw)
	case metamodel.PropertyTypeDecimal:
		return DecimalValue(raw)
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		return coerceDate(prop, raw)
	case metamodel.PropertyTypeBoolean:
		return coerceBool(raw)
	default:
		if s, ok := raw.(string); ok {
			return predicate.NewString(s)
		}
		// custom enum-like types resolve to string; a non-string raw
		// under one still binds Nil (off-type).
		_ = meta
		return predicate.NewNil()
	}
}

// coerceInt binds an integer field by [propmatch.Integer], the rule the
// store's integer range predicate shares. A fractional float, an
// out-of-range value or a non-numeric string binds Nil (no silent
// truncation).
func coerceInt(raw any) predicate.Value {
	if n, ok := propmatch.Integer(raw); ok {
		return predicate.NewInt(n)
	}
	return predicate.NewNil()
}

// DecimalValue binds a stored decimal value (a string in decimal notation,
// or a YAML/JSON number; see [metamodel.ParseDecimal]) as a predicate
// Decimal. A value that is not a decimal binds Nil, as an off-type integer
// does. Every binder of a decimal field goes through here, so the ACL and
// the condition engine read a decimal the same way.
func DecimalValue(raw any) predicate.Value {
	r, _, err := metamodel.ParseDecimal(raw)
	if err != nil {
		return predicate.NewNil()
	}
	return predicate.NewDecimal(r)
}

// coerceDate binds a date/datetime field. YAML decodes an unquoted date
// scalar to time.Time and a quoted one to string, so both are handled; a
// string is parsed via metamodel.ParseDateValue against the field format.
func coerceDate(prop *metamodel.PropertyDef, raw any) predicate.Value {
	switch v := raw.(type) {
	case time.Time:
		return predicate.NewDate(v)
	case string:
		if t, err := metamodel.ParseDateValue(v, prop); err == nil {
			return predicate.NewDate(t)
		}
	}
	return predicate.NewNil()
}

func coerceBool(raw any) predicate.Value {
	switch v := raw.(type) {
	case bool:
		return predicate.NewBool(v)
	case string:
		switch v {
		case "true":
			return predicate.NewBool(true)
		case "false":
			return predicate.NewBool(false)
		}
	}
	return predicate.NewNil()
}
