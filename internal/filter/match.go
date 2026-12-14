package filter

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/propmatch"
)

// ErrRowsNotFilterable is returned when a filter names a rows property
// (TKT-0VGEGH3): its value is a list of objects, which no filter operator
// compares.
var ErrRowsNotFilterable = errors.New("rows properties cannot be filtered")

// Match checks if a record's property matches a filter.
func Match(rec Record, filter *Filter, propDef *metamodel.PropertyDef, m *metamodel.Metamodel) (bool, error) {
	if propDef != nil && propDef.Type == metamodel.PropertyTypeRows {
		return false, fmt.Errorf("%w: %q is a rows property", ErrRowsNotFilterable, filter.Property)
	}
	val := rec.Properties[filter.Property]

	// Handle list types (multi-select) - check if any element matches
	switch list := val.(type) {
	case []string:
		elems := make([]any, len(list))
		for i, item := range list {
			elems[i] = item
		}
		return matchList(elems, filter, propDef, m)
	case []any:
		return matchList(list, filter, propDef, m)
	}

	// Emptiness is decided by internal/propmatch — the single authoritative
	// definition, shared with the store layer so a pushed-down `prop=` means
	// exactly what it means here. See that package's doc for the rule:
	//   - property=value  -> false (missing/empty is not equal to a value)
	//   - property!=value -> false (must not match "not equal to value")
	//   - property=       -> true  (missing/empty matches "is empty")
	//   - property!=      -> false (does not match "is not empty")
	//
	// Only OpEqual/OpNotEqual are delegated: the ordered and pattern
	// operators need the property's declared type, so they fall through to
	// the metamodel-aware comparison below (and to its error for an empty
	// operand).
	if propmatch.IsEmpty(val) || filter.Value == "" {
		switch filter.Operator {
		case OpEqual, OpNotEqual:
			op := propmatch.OpEqual
			if filter.Operator == OpNotEqual {
				op = propmatch.OpNotEqual
			}
			return propmatch.Decide(val, op, filter.Value) == propmatch.Match, nil
		case OpLess, OpLessEqual, OpGreater, OpGreaterEqual, OpRegex, OpFuzzy:
			// An empty operand on an ordered/pattern operator: an empty
			// VALUE falls through to type-specific matching (which errors
			// appropriately), but an empty property never matches one.
			if propmatch.IsEmpty(val) {
				return false, nil
			}
		}
	}

	// Validate operator is supported for this property type
	if err := validateOperatorForType(filter.Operator, propDef, m); err != nil {
		return false, err
	}

	// Match based on property type
	switch propDef.Type {
	case metamodel.PropertyTypeString:
		return matchString(val, filter)
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		// datetime reuses matchDate: ParseDateValue yields a full time.Time
		// (incl. time-of-day), so comparison is instant-granular. Equality
		// is therefore strict-instant, not day-granular.
		return matchDate(val, filter, propDef)
	case metamodel.PropertyTypeInteger:
		return matchInteger(val, filter)
	case metamodel.PropertyTypeDecimal:
		return matchDecimal(val, filter)
	case metamodel.PropertyTypeBoolean:
		return matchBoolean(val, filter)
	case "status", "priority":
		// Legacy built-in types - treat as enum
		return matchEnumLegacy(val, filter, propDef.Type, m)
	default:
		if values, ok := EnumValues(m, *propDef); ok {
			return matchEnum(val, filter, values)
		}
		// Unknown type - fall back to string comparison
		return matchString(val, filter)
	}
}

// EnumValues returns the declared values Match compares an enum property
// against: an inline enum's values, or a custom type's. The legacy built-in
// status and priority types are matched by their own rule, so they report
// false, as does any other type.
func EnumValues(m *metamodel.Metamodel, pd metamodel.PropertyDef) ([]string, bool) {
	switch pd.Type {
	case "status", "priority":
		return nil, false
	case metamodel.PropertyTypeEnum:
		return pd.Values, true
	}
	if ct, ok := m.Types[pd.Type]; ok {
		return ct.Values, true
	}
	return nil, false
}

// matchList compares a list with the filter, each element by the property's
// declared type. != holds when no element equals the value, and every other
// operator when any element matches. An empty list and an empty filter value
// follow [propmatch.Decide], as for a scalar.
//
// An element that is not of the declared type matches nothing. On a property
// declared as one value it is an error when no element matches, as it is for
// a malformed scalar.
func matchList(list []any, filter *Filter, propDef *metamodel.PropertyDef, m *metamodel.Metamodel) (bool, error) {
	equality := filter.Operator == OpEqual || filter.Operator == OpNotEqual
	if len(list) == 0 || (equality && filter.Value == "") {
		if !equality {
			return false, nil
		}
		op := propmatch.OpEqual
		if filter.Operator == OpNotEqual {
			op = propmatch.OpNotEqual
		}
		return propmatch.Decide(list, op, filter.Value) == propmatch.Match, nil
	}
	if err := checkListClause(filter, propDef, m); err != nil {
		return false, err
	}

	elem := *filter
	if filter.Operator == OpNotEqual {
		elem.Operator = OpEqual
	}
	var malformed error
	found := slices.ContainsFunc(list, func(item any) bool {
		matched, err := matchElement(item, &elem, propDef)
		if err != nil {
			malformed = err
		}
		return err == nil && matched
	})
	if !found && malformed != nil && propDef != nil && !propDef.List {
		return false, malformed
	}
	return found != (filter.Operator == OpNotEqual), nil
}

// matchElement compares one list element by the declared type. An enum or
// custom type compares as a string, without a check that the filter value is
// one of its values.
func matchElement(item any, filter *Filter, propDef *metamodel.PropertyDef) (bool, error) {
	switch listElemType(propDef) {
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		return matchDate(item, filter, propDef)
	case metamodel.PropertyTypeInteger:
		return matchInteger(item, filter)
	case metamodel.PropertyTypeDecimal:
		return matchDecimal(item, filter)
	case metamodel.PropertyTypeBoolean:
		return matchBoolean(item, filter)
	default:
		return matchString(item, filter)
	}
}

// listElemType is the declared type of a list's elements.
//
// Nil: accepted — a property without a definition compares as a string.
func listElemType(propDef *metamodel.PropertyDef) string {
	if propDef == nil {
		return metamodel.PropertyTypeString
	}
	return propDef.Type
}

// checkListClause returns the error a clause gives on every non-empty list:
// an operator the element type does not support, or a value that does not
// parse as that type, which includes a date variable the caller did not bind.
func checkListClause(f *Filter, propDef *metamodel.PropertyDef, m *metamodel.Metamodel) error {
	if err := checkListOperator(f.Operator, propDef, m); err != nil {
		return err
	}
	if parsedByType(listElemType(propDef)) {
		return checkFilterValue(f.Value, propDef)
	}
	return nil
}

// checkListOperator returns an error for an operator that the elements of a
// list do not support. Elements compared as strings, enum values included,
// support every operator except the ordered ones.
func checkListOperator(op Operator, propDef *metamodel.PropertyDef, m *metamodel.Metamodel) error {
	typ := listElemType(propDef)
	if parsedByType(typ) {
		return validateOperatorForType(op, propDef, m)
	}
	if isOrdered(op) {
		return fmt.Errorf("operator %q not supported for a list of %s", op, typ)
	}
	return nil
}

func isOrdered(op Operator) bool {
	return op == OpLess || op == OpLessEqual || op == OpGreater || op == OpGreaterEqual
}

// parsedByType reports whether a filter value on a property of type typ is
// parsed, rather than compared as a string.
func parsedByType(typ string) bool {
	switch typ {
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime, metamodel.PropertyTypeInteger,
		metamodel.PropertyTypeDecimal, metamodel.PropertyTypeBoolean:
		return true
	}
	return false
}

// checkFilterValue returns an error when value does not parse as a number,
// date or boolean property's type. Any value suits another type.
func checkFilterValue(value string, propDef *metamodel.PropertyDef) error {
	var err error
	switch propDef.Type {
	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime:
		_, err = metamodel.ParseDateValue(value, propDef)
	case metamodel.PropertyTypeInteger:
		_, err = metamodel.ParseIntegerValue(value)
	case metamodel.PropertyTypeDecimal:
		_, _, err = metamodel.ParseDecimal(value)
	case metamodel.PropertyTypeBoolean:
		_, err = metamodel.ParseBooleanValue(value)
	}
	if err != nil {
		return fmt.Errorf("invalid %s %q in filter: %w", propDef.Type, value, err)
	}
	return nil
}

// MatchAll checks if a record matches all filters (AND semantics).
func MatchAll(
	rec Record, filters []*Filter, entityDef *metamodel.EntityDef, m *metamodel.Metamodel,
) (bool, error) {
	for _, f := range filters {
		propDef, ok := entityDef.Properties[f.Property]
		if !ok {
			return false, fmt.Errorf("unknown property %q for entity type %q", f.Property, rec.Type)
		}

		matches, err := Match(rec, f, &propDef, m)
		if err != nil {
			return false, err
		}
		if !matches {
			return false, nil
		}
	}
	return true, nil
}

// CheckClause returns the error [Match] gives f on every non-empty value of
// a property declared as propDef: a rows property, an operator its type does
// not support, or a value that does not parse as a number, date or boolean
// type. A date variable is accepted, because the caller binds it later (see
// [BindDateVariables]). Nil when f can match.
func CheckClause(f *Filter, propDef *metamodel.PropertyDef, m *metamodel.Metamodel) error {
	if propDef.Type == metamodel.PropertyTypeRows {
		return fmt.Errorf("%w: %q is a rows property", ErrRowsNotFilterable, f.Property)
	}
	checkOperator := validateOperatorForType
	if propDef.List {
		checkOperator = checkListOperator
	}
	if err := checkOperator(f.Operator, propDef, m); err != nil {
		return err
	}
	if f.Value == "" && (f.Operator == OpEqual || f.Operator == OpNotEqual) {
		return nil
	}
	if _, ok := DateVariable(f.Value); ok && isDateType(propDef.Type) {
		return nil
	}
	return checkFilterValue(f.Value, propDef)
}

func isDateType(typ string) bool {
	return typ == metamodel.PropertyTypeDate || typ == metamodel.PropertyTypeDatetime
}

// validateOperatorForType checks if an operator is valid for a property type
func validateOperatorForType(op Operator, propDef *metamodel.PropertyDef, m *metamodel.Metamodel) error {
	propType := propDef.Type

	// Determine the effective type category
	isEnum := propType == metamodel.PropertyTypeEnum || propType == "status" || propType == "priority"
	if !isEnum {
		if _, ok := m.Types[propType]; ok {
			isEnum = true
		}
	}

	switch propType {
	case metamodel.PropertyTypeString:
		// String supports: =, !=, =~ (regex)
		if op == OpLess || op == OpLessEqual || op == OpGreater || op == OpGreaterEqual {
			return fmt.Errorf("operator %q not supported for string property", op)
		}

	case metamodel.PropertyTypeDate, metamodel.PropertyTypeDatetime, metamodel.PropertyTypeInteger,
		metamodel.PropertyTypeDecimal:
		// Date, datetime, integer and decimal support: =, !=, <, <=, >, >=
		if op == OpRegex || op == OpFuzzy {
			return fmt.Errorf("operator %q not supported for %s property", op, propType)
		}

	case metamodel.PropertyTypeBoolean:
		// Boolean supports: =, !=
		if op != OpEqual && op != OpNotEqual {
			return fmt.Errorf("operator %q not supported for boolean property", op)
		}

	default:
		// Enum types (including custom types) support: =, !=, =~ (regex).
		// An enum value is stored as a string, so a regex applies to it.
		if isEnum {
			if op != OpEqual && op != OpNotEqual && op != OpRegex {
				return fmt.Errorf("operator %q not supported for enum property", op)
			}
		}
	}

	return nil
}

// matchString matches a string property value
func matchString(val any, filter *Filter) (bool, error) {
	s, ok := val.(string)
	if !ok {
		return false, fmt.Errorf("expected string value, got %T", val)
	}

	switch filter.Operator {
	case OpEqual:
		if filter.IsGlob {
			// Use pre-compiled regex from finalizeFilter
			if filter.Regex == nil {
				return false, errors.New("glob pattern not compiled")
			}
			return filter.Regex.MatchString(s), nil
		}
		return s == filter.Value, nil

	case OpNotEqual:
		if filter.IsGlob {
			// Use pre-compiled regex from finalizeFilter
			if filter.Regex == nil {
				return false, errors.New("glob pattern not compiled")
			}
			return !filter.Regex.MatchString(s), nil
		}
		return s != filter.Value, nil

	case OpRegex:
		return filter.Regex.MatchString(s), nil

	case OpFuzzy:
		// Use FuzzyTarget for fuzzy matching (populated by finalizeFilter)
		target := filter.FuzzyTarget
		if target == "" {
			// Empty fuzzy target - no match possible
			return false, nil
		}

		// If wildcard pattern exists, use a two-phase match:
		// 1. The value must match the full glob pattern (fuzzyTarget + wildcards)
		// 2. The prefix of the value (same length as fuzzyTarget) must be similar to fuzzyTarget
		if filter.WildcardRe != nil {
			// First: value must match the glob pattern
			if !filter.WildcardRe.MatchString(s) {
				return false, nil
			}

			// Second: compare fuzzy target against a prefix of the value
			// Use the length of the fuzzy target to extract the prefix
			targetRunes := []rune(target)
			valueRunes := []rune(s)
			if len(valueRunes) < len(targetRunes) {
				// Value is shorter than target - no match possible
				return false, nil
			}
			prefix := string(valueRunes[:len(targetRunes)])
			similarity := TrigramSimilarity(prefix, target)
			return similarity >= DefaultFuzzyThreshold, nil
		}

		// No wildcard: pure fuzzy matching against the whole value
		similarity := TrigramSimilarity(s, target)
		return similarity >= DefaultFuzzyThreshold, nil

	default:
		return false, fmt.Errorf("operator %q not supported for string", filter.Operator)
	}
}

// matchDate matches a date or datetime property value. The entity value may
// be a string (machine/quoted) or a time.Time — yaml.v3 auto-decodes an
// unquoted timestamp/date scalar to time.Time, so both must be accepted.
// Comparison is instant-granular for both date and datetime; for datetime
// this makes equality strict-instant.
func matchDate(val any, filter *Filter, propDef *metamodel.PropertyDef) (bool, error) {
	var entityDate time.Time
	switch v := val.(type) {
	case time.Time:
		entityDate = v
	case string:
		parsed, err := metamodel.ParseDateValue(v, propDef)
		if err != nil {
			return false, fmt.Errorf("invalid date value %q: %w", v, err)
		}
		entityDate = parsed
	default:
		return false, fmt.Errorf("expected date string or time.Time value, got %T", val)
	}

	// Parse filter's date value
	filterDate, err := metamodel.ParseDateValue(filter.Value, propDef)
	if err != nil {
		return false, fmt.Errorf("invalid date in filter %q (expected format: %s): %w",
			filter.Value, propDef.GetDateFormat(), err)
	}

	switch filter.Operator {
	case OpEqual:
		return entityDate.Equal(filterDate), nil
	case OpNotEqual:
		return !entityDate.Equal(filterDate), nil
	case OpLess:
		return entityDate.Before(filterDate), nil
	case OpLessEqual:
		return entityDate.Before(filterDate) || entityDate.Equal(filterDate), nil
	case OpGreater:
		return entityDate.After(filterDate), nil
	case OpGreaterEqual:
		return entityDate.After(filterDate) || entityDate.Equal(filterDate), nil
	default:
		return false, fmt.Errorf("operator %q not supported for date", filter.Operator)
	}
}

// matchInteger matches an integer property value
func matchInteger(val any, filter *Filter) (bool, error) {
	entityVal, err := metamodel.ParseIntegerValue(val)
	if err != nil {
		return false, fmt.Errorf("invalid integer value: %w", err)
	}

	filterVal, err := metamodel.ParseIntegerValue(filter.Value)
	if err != nil {
		return false, fmt.Errorf("invalid integer in filter %q: %w", filter.Value, err)
	}

	switch filter.Operator {
	case OpEqual:
		return entityVal == filterVal, nil
	case OpNotEqual:
		return entityVal != filterVal, nil
	case OpLess:
		return entityVal < filterVal, nil
	case OpLessEqual:
		return entityVal <= filterVal, nil
	case OpGreater:
		return entityVal > filterVal, nil
	case OpGreaterEqual:
		return entityVal >= filterVal, nil
	default:
		return false, fmt.Errorf("operator %q not supported for integer", filter.Operator)
	}
}

// matchDecimal matches a decimal property value numerically and exactly:
// "12.50" equals "12.5", and "9" is less than "10".
func matchDecimal(val any, filter *Filter) (bool, error) {
	entityVal, _, err := metamodel.ParseDecimal(val)
	if err != nil {
		return false, fmt.Errorf("invalid decimal value: %w", err)
	}
	filterVal, _, err := metamodel.ParseDecimal(filter.Value)
	if err != nil {
		return false, fmt.Errorf("invalid decimal in filter %q: %w", filter.Value, err)
	}
	return decideOrdered(filter.Operator, entityVal.Cmp(filterVal), "decimal")
}

// decideOrdered applies a comparison operator to the result of a
// three-way compare.
func decideOrdered(op Operator, cmp int, typeName string) (bool, error) {
	switch op {
	case OpEqual:
		return cmp == 0, nil
	case OpNotEqual:
		return cmp != 0, nil
	case OpLess:
		return cmp < 0, nil
	case OpLessEqual:
		return cmp <= 0, nil
	case OpGreater:
		return cmp > 0, nil
	case OpGreaterEqual:
		return cmp >= 0, nil
	default:
		return false, fmt.Errorf("operator %q not supported for %s", op, typeName)
	}
}

// matchBoolean matches a boolean property value
func matchBoolean(val any, filter *Filter) (bool, error) {
	entityVal, err := metamodel.ParseBooleanValue(val)
	if err != nil {
		return false, fmt.Errorf("invalid boolean value: %w", err)
	}

	filterVal, err := metamodel.ParseBooleanValue(filter.Value)
	if err != nil {
		return false, fmt.Errorf("invalid boolean in filter %q: %w", filter.Value, err)
	}

	switch filter.Operator {
	case OpEqual:
		return entityVal == filterVal, nil
	case OpNotEqual:
		return entityVal != filterVal, nil
	default:
		return false, fmt.Errorf("operator %q not supported for boolean", filter.Operator)
	}
}

// matchEnum matches an enum property value
func matchEnum(val any, filter *Filter, allowedValues []string) (bool, error) {
	s, ok := val.(string)
	if !ok {
		return false, fmt.Errorf("expected string value for enum, got %T", val)
	}

	// A regex is a pattern, not a value, so it skips the allowed-value
	// check below. A misspelled pattern therefore matches nothing rather
	// than erroring the way a misspelled `=` value does.
	if filter.Operator == OpRegex {
		if filter.Regex == nil {
			return false, errors.New("regex pattern not compiled")
		}
		return filter.Regex.MatchString(s), nil
	}

	// Special case: allow empty string for = and != operators
	// This enables checking if a property has any value (e.g., "priority!=" means "has priority")
	if filter.Value == "" {
		switch filter.Operator {
		case OpEqual:
			return s == "", nil
		case OpNotEqual:
			return s != "", nil
		default:
			return false, fmt.Errorf("operator %q not supported for enum", filter.Operator)
		}
	}

	// Validate filter value is a valid enum value
	filterValid := slices.Contains(allowedValues, filter.Value)
	if !filterValid {
		return false, fmt.Errorf("invalid value %q (allowed: %s)", filter.Value, strings.Join(allowedValues, ", "))
	}

	switch filter.Operator {
	case OpEqual:
		return s == filter.Value, nil
	case OpNotEqual:
		return s != filter.Value, nil
	default:
		return false, fmt.Errorf("operator %q not supported for enum", filter.Operator)
	}
}

// matchEnumLegacy matches legacy status/priority types
func matchEnumLegacy(val any, filter *Filter, legacyType string, m *metamodel.Metamodel) (bool, error) {
	s, ok := val.(string)
	if !ok {
		return false, fmt.Errorf("expected string value, got %T", val)
	}

	// Get allowed values from model package
	var allowedValues []string
	switch legacyType {
	case "status":
		allowedValues = []string{"draft", "proposed", "accepted", "deprecated", "rejected", "retired"}
	case "priority":
		allowedValues = []string{"critical", "high", "medium", "low"}
	}

	// Check if there's a custom type override
	if customType, ok := m.Types[legacyType]; ok {
		allowedValues = customType.Values
	}

	return matchEnum(s, filter, allowedValues)
}
