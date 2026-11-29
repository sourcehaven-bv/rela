package predicatefns

import (
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/predicate"
)

// ScalarType maps a scalar metamodel property type to its canonical
// predicate type — the single source of truth for the type CHOICE that
// every predicate consumer shares (RR-TBG91, RR-23W88J):
//
//   - integer            -> IntType
//   - decimal            -> DecimalType (exact; see predicate.Decimal)
//   - date / datetime     -> DateTypeWithLayout(field format) so string
//     literals coerce against the field's declared layout at compile
//   - boolean             -> BoolType
//   - string / enum / rrule / an enum-like custom (named) type -> StringType
//   - file, external_ref, and any type predicate cannot model -> (nil, false)
//
// The (Type, ok) shape lets a caller OMIT a field it can't model so a
// predicate referencing it fails at compile ("unknown variable") rather
// than evaluating against a wrong runtime type. `meta` is consulted only
// to resolve a custom named type to string-valued; pass nil to skip that
// resolution (a named type then reports unmodelled).
//
// This function owns the int/date/bool decision; consumers
// (predicatefns.EntityRecordType, affordances) share it so the
// integer->Int / date->Date choice can never drift between them again.
func ScalarType(meta *metamodel.Metamodel, typeName string) (predicate.Type, bool) {
	switch typeName {
	case metamodel.PropertyTypeInteger:
		return predicate.IntType, true
	case metamodel.PropertyTypeDecimal:
		return predicate.DecimalType, true
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		// Layout is resolved per-property by ScalarTypeForProp; without a
		// PropertyDef here we fall back to the bare DateType (default
		// layouts). Callers that have the PropertyDef should use
		// ScalarTypeForProp to honor a custom `format:`.
		return predicate.DateType, true
	case metamodel.PropertyTypeBoolean:
		return predicate.BoolType, true
	case "", metamodel.PropertyTypeString, metamodel.PropertyTypeEnum,
		metamodel.PropertyTypeRrule:
		return predicate.StringType, true
	case metamodel.PropertyTypeFile, metamodel.PropertyTypeExternalRef, metamodel.PropertyTypeRows:
		// An external ref is a map; predicates cannot reach into it
		// (TKT-SM20FG), so a reference to one fails at compile.
		return nil, false
	}
	// Custom named types: an enum-like custom type carries string values.
	if meta != nil {
		if _, ok := meta.Types[typeName]; ok {
			return predicate.StringType, true
		}
	}
	return nil, false
}

// ScalarTypeForProp is ScalarType with the property's declared date
// layout applied: a date/datetime property maps to
// DateTypeWithLayout(prop.GetDateFormat()) so string date literals in a
// predicate parse against the field's real format at compile time. For
// every non-date type it defers to ScalarType.
//
// A roll-up property is not modeled (TKT-6I2OPG): its value exists only in
// a read response, computed with the reader's access, and is never stored.
// Leaving it out of every record type makes each predicate surface (ACL
// `when:`, automations, validations, transitions, actions, computed
// properties) refuse it at load rather than compare against nothing.
func ScalarTypeForProp(meta *metamodel.Metamodel, prop *metamodel.PropertyDef) (predicate.Type, bool) {
	if prop.Rollup != nil {
		return nil, false
	}
	switch prop.Type {
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		return predicate.DateTypeWithLayout(prop.GetDateFormat()), true
	default:
		return ScalarType(meta, prop.Type)
	}
}

// EntityRecordType builds the predicate.RecordType for an entity type by
// mapping each declared property to its predicate type via
// ScalarTypeForProp. This is the metamodel->Env adapter: it is what lets
// a predicate like `entity.due < '2026-02-01'` coerce the date literal at
// COMPILE time against the field's real layout — the metamodel knowledge
// (type, list-ness, date format) enters here as plain predicate.Type
// values, so the predicate package never imports metamodel (arch-fenced).
//
// A property whose type predicate cannot model (file, unknown) is OMITTED
// — a predicate referencing it fails at compile rather than evaluating
// against a wrong type. A `list: true` property wraps the scalar mapping
// in a ListType; `contains(entity.tags, 'x')` then type-checks.
//
// This is the SINGLE canonical adapter (RR-TBG91). affordances shares the
// scalar type choice via ScalarType/ScalarTypeForProp; it layers its own
// id/type pseudo-fields on top (see affordances.entityRecordType).
func EntityRecordType(meta *metamodel.Metamodel, def *metamodel.EntityDef) predicate.RecordType {
	return entityRecordType(meta, def, ScalarTypeForProp)
}

// EntityRecordTypeWithRollups is [EntityRecordType] that also declares each
// roll-up property at its declared type. Only a surface whose caller
// computes the roll-ups a condition reads for every row it judges may use
// it: a list `condition:` ([Evaluator.CompileWithRollups]).
func EntityRecordTypeWithRollups(meta *metamodel.Metamodel, def *metamodel.EntityDef) predicate.RecordType {
	return entityRecordType(meta, def, rollupOrScalarType)
}

// rollupOrScalarType is [ScalarTypeForProp] that types a roll-up property
// by the type it declares.
func rollupOrScalarType(meta *metamodel.Metamodel, prop *metamodel.PropertyDef) (predicate.Type, bool) {
	if prop.Rollup == nil {
		return ScalarTypeForProp(meta, prop)
	}
	value := *prop
	value.Rollup = nil
	return ScalarTypeForProp(meta, &value)
}

func entityRecordType(
	meta *metamodel.Metamodel, def *metamodel.EntityDef,
	typeOf func(*metamodel.Metamodel, *metamodel.PropertyDef) (predicate.Type, bool),
) predicate.RecordType {
	rt := make(predicate.RecordType, len(def.Properties))
	for name, prop := range def.Properties {
		p := prop
		scalar, ok := typeOf(meta, &p)
		if !ok {
			continue // unmodelled type: omit so a reference fails at compile
		}
		if prop.List {
			rt[name] = predicate.ListType{Elem: scalar}
			continue
		}
		rt[name] = scalar
	}
	return rt
}
