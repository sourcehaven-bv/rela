package metamodel

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// validIDPrefixBase matches a prefix after trimming one trailing dash:
// the character set entity IDs allow. Dashes are permitted here — the
// dash-run constraints (no "--", no trailing dash on the base) are
// checked separately below so the non-dash case gets a more targeted
// error message.
var validIDPrefixBase = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// unsafeSchemaNameChar matches any character that must NOT appear in an
// entity-type or property name because these names are interpolated into
// backend DDL by the derived-schema reconciler (a partial unique index over
// `properties->>'<name>'` per `type = '<type>'`, TKT-3Q0GP1). The reconciler
// escapes them as SQL string LITERALS (there is no bind parameter for a DDL
// identifier or JSON key), so the only characters that can break out are the
// single-quote and backslash; control characters (newlines, tabs, NUL) are
// forbidden defensively — they have no legitimate use in a name and each is a
// classic escaping-bypass vector. Everything else a YAML metamodel legitimately
// uses — letters (incl. non-ASCII), digits, underscore, dash, internal spaces,
// dots — is permitted, matching the metamodel's existing lenient naming.
var unsafeSchemaNameChar = regexp.MustCompile(`['\\\x00-\x1f\x7f]`)

// ValidateSchemaName reports whether name is safe to interpolate into
// reconciler DDL (see [unsafeSchemaNameChar]). It is intentionally a blocklist
// of dangerous characters rather than an allowlist, because entity-type and
// property names in shipped metamodels legitimately use dashes and internal
// spaces (e.g. "review-response", "some property"); an allowlist would reject
// existing valid schemas. It also rejects a leading/trailing space, which is a
// likely typo and confuses the DDL literal. Exported so the reconciler can
// re-check as defense-in-depth before emitting DDL rather than trusting that
// load-time validation ran.
func ValidateSchemaName(name string) error {
	if name == "" {
		return errors.New("name must not be empty")
	}
	if loc := unsafeSchemaNameChar.FindStringIndex(name); loc != nil {
		return fmt.Errorf("name %q contains an unsafe character at position %d "+
			"(quotes, backslashes, and control characters are not allowed)", name, loc[0])
	}
	if strings.TrimSpace(name) != name {
		return fmt.Errorf("name %q must not have leading or trailing whitespace", name)
	}
	return nil
}

// ValidateIDPrefix rejects id_prefix values whose generated IDs would
// fail entity ID validation (BUG-RHFHTH). Generated short/sequential
// IDs have the shape <base>-<suffix>, where base is the prefix with
// one trailing dash trimmed — so the base must be non-empty, contain
// only [A-Za-z0-9_-], start with a letter or digit, and neither
// contain nor end in a dash run that would re-create the forbidden
// "--" sequence (reserved as the relation key separator). Enforced at
// metamodel load; entity.GenerateShortID assumes a load-validated
// prefix.
func ValidateIDPrefix(prefix string) error {
	base := strings.TrimSuffix(prefix, "-")
	if base == "" {
		return fmt.Errorf("id_prefix %q has no characters besides %q", prefix, "-")
	}
	if !validIDPrefixBase.MatchString(base) {
		return fmt.Errorf(
			"id_prefix %q contains characters not allowed in entity IDs (allowed: A-Z a-z 0-9 _ -)", prefix)
	}
	if strings.Contains(base, "--") || strings.HasSuffix(base, "-") {
		return fmt.Errorf(
			"id_prefix %q would generate IDs with consecutive dashes (\"--\" is the relation key separator)",
			prefix)
	}
	// entity.ValidateID requires an ID to start with a letter or digit, and
	// the prefix is that ID's first characters — so a prefix leading with "-"
	// or "_" mints IDs the store then refuses (BUG-TOXQAA / issue #993, found
	// by FuzzGenerateShortID with prefix "_"). This is the same class as the
	// "--" rule above: a load-time gate on the prefix, so the failure names
	// the schema line that caused it rather than surfacing later as a
	// rejected write. Spelled out rather than folded into validIDPrefixBase
	// so the message can say which character is at fault.
	if base[0] == '-' || base[0] == '_' {
		return fmt.Errorf(
			"id_prefix %q must start with a letter or digit (entity IDs may not begin with %q)",
			prefix, base[0:1])
	}
	return nil
}

// ValidationErrorType indicates the kind of validation error.
type ValidationErrorType string

const (
	ValidationErrorRequired     ValidationErrorType = "required"
	ValidationErrorInvalidValue ValidationErrorType = "invalid_value"
	ValidationErrorInvalidType  ValidationErrorType = "invalid_type"
	ValidationErrorUnknownType  ValidationErrorType = "unknown_type"
	ValidationErrorIDPrefix     ValidationErrorType = "id_prefix"
	// ValidationErrorUnique reports a duplicate value for a property
	// declared `unique: true`. It is a HARD error (IsSoft returns false):
	// a natural-key collision is a constraint violation the write path
	// must reject with a 422, not a tolerable hand-edit state. Unlike the
	// other types, this one is raised by the entitymanager write path
	// (which can query other entities), not by the pure per-entity
	// [Validator.ValidateEntity].
	ValidationErrorUnique ValidationErrorType = "unique"
	// ValidationErrorExternalRef reports a malformed `external_ref` value
	// (TKT-SM20FG). It is HARD: a ref is written by a sync script, never
	// by hand, and a malformed one would break uniqueness and lookup.
	ValidationErrorExternalRef ValidationErrorType = "invalid_external_ref"
	// ValidationErrorRule reports a write that violates a validation rule
	// declared `enforce: write` (TKT-5CESLHD). It is HARD: the operator
	// declared the rule blocking. Like the unique check it is raised by the
	// entitymanager write path, not by [Validator.ValidateEntity]. Property
	// is empty, because a rule is about the entity, not one property.
	ValidationErrorRule ValidationErrorType = "rule"
	// ValidationErrorScope reports an edge of a relation declared `within:`
	// whose target is not owned by the source's scope (TKT-5GK80Q9). It is
	// HARD and raised by the entitymanager write path. Property names the
	// scoped relation, so a form can show the failure at that field.
	ValidationErrorScope ValidationErrorType = "scope"
	// ValidationErrorHook reports a write a before-save hook refused with
	// error(msg) (RES-CMIRNKV). It is HARD and raised by the entitymanager
	// write path. Message is the operator's text and may quote a value.
	ValidationErrorHook ValidationErrorType = "hook"
)

// ValidationError represents a structured validation error with field information.
//
// A built-in Message never quotes the property's value. It reaches the
// writer as a 422 or as a warning on a 200, and the writer may not be
// allowed to see the value: a hidden field that holds an invalid value is
// validated on every write of its entity (BUG-197XPAU). Name the rule the
// value broke (the format, the allowed values, the bounds) instead. The
// unique check follows the same rule for the same reason. A message the
// operator writes, such as a pattern's `error:`, is the operator's to keep
// free of values.
type ValidationError struct {
	Type     ValidationErrorType
	Property string // The property name that failed validation (empty for entity-level errors)
	Message  string // Human-readable error message
	// Fields and Description are set for a [ValidationErrorRule] only:
	// the properties the rule's then side reads (its when side's when the
	// then side reads none), sorted, so a form can show the failure at a
	// field; and the rule's operator-written description, without the
	// rule name Message adds (BUG-53GP5F5).
	Fields      []string
	Description string
	// Row and RowField are set for a finding in a rows value: the 1-based
	// row and, for a cell finding, the field. Row is 0 otherwise.
	Row      int
	RowField string
}

// RowPointer returns the JSON pointer suffix of a rows finding below its
// property, "/<index>[/<field>]" with a 0-based index, or "" when Row is 0.
func (e *ValidationError) RowPointer() string {
	if e.Row <= 0 {
		return ""
	}
	out := "/" + strconv.Itoa(e.Row-1)
	if e.RowField != "" {
		out += "/" + strings.ReplaceAll(strings.ReplaceAll(e.RowField, "~", "~0"), "/", "~1")
	}
	return out
}

// Error implements the error interface.
func (e *ValidationError) Error() string {
	return e.Message
}

// IsSoft reports whether the error describes a soft condition per
// DEC-HWZHA — a state a hand-edited markdown file can produce that
// the API should tolerate at write time and surface as a warning
// rather than reject with a 422.
//
// Property-level mistakes (required-field-missing, type mismatch,
// invalid value such as out-of-enum / bad date / bad RRULE) are soft:
// the file already on disk likely contains them after a hand-edit, so
// rejecting them on the next API write would create a hostile
// asymmetry. Entity-level structural problems (unknown entity type,
// ID prefix that doesn't match the type) are hard: the storage layer
// can't construct a path to persist the entity at all.
//
// The categorization lives next to the error type so every consumer
// (workspace, future per-edge endpoints, MCP, etc.) gets a single
// authoritative answer.
func (e *ValidationError) IsSoft() bool {
	//exhaustive:ignore // Default-false fall-through is the intent.
	switch e.Type {
	case ValidationErrorRequired,
		ValidationErrorInvalidType,
		ValidationErrorInvalidValue:
		return true
	}
	return false
}

// Validator checks entity, relation and property values against a
// metamodel. The zero value is not usable; construct it with [NewValidator].
type Validator struct {
	meta *Metamodel
}

// NewValidator returns a Validator over m.
//
// Nil: rejected — panics. It panics rather than returning an error because it
// is a value constructor called inline, not a wiring constructor: every caller
// already holds a loaded metamodel, so a nil one is a programming bug.
func NewValidator(m *Metamodel) Validator {
	if m == nil {
		panic("metamodel.NewValidator: nil metamodel")
	}
	return Validator{meta: m}
}

// ValidateRelation checks if a relation is valid between two entity types
func (v Validator) ValidateRelation(relationType, fromType, toType string) error {
	rel, ok := v.meta.GetRelationDef(relationType)
	if !ok {
		return &RelationNotFoundError{Name: relationType}
	}

	for _, end := range []struct {
		typ      string
		isSource bool
	}{{fromType, true}, {toType, false}} {
		if code := RelationEndCode(rel, end.typ, end.isSource); code != "" {
			return &InvalidRelationError{
				Relation: relationType,
				From:     fromType,
				To:       toType,
				Message:  relationEndMessages[code],
				Code:     code,
			}
		}
	}
	return nil
}

// relationEndMessages is the [InvalidRelationError.Message] of each code.
var relationEndMessages = map[string]string{
	CodeSourceTypeNotAllowed: "source entity type not allowed",
	CodeTargetTypeNotAllowed: "target entity type not allowed",
}

// RelationEndCode checks one end of an edge of rel: the source when isSource,
// else the target. It returns [CodeSourceTypeNotAllowed] or
// [CodeTargetTypeNotAllowed] when rel does not allow typ at that end, and ""
// when it does. [Validator.ValidateRelation] checks the source end first; a
// caller that checks the ends separately keeps that order, so both report the
// same code for an edge that is wrong at both ends.
func RelationEndCode(rel *RelationDef, typ string, isSource bool) string {
	if isSource {
		if !slices.Contains(rel.From, typ) {
			return CodeSourceTypeNotAllowed
		}
		return ""
	}
	if !slices.Contains(rel.To, typ) {
		return CodeTargetTypeNotAllowed
	}
	return ""
}

// ValidateProperties validates a properties map against a PropertySchema.
// This is shared between entity and relation validation.
func (v Validator) ValidateProperties(props map[string]any, schema PropertySchema) []*ValidationError {
	var errs []*ValidationError

	// Check required properties
	for propName, propDef := range schema.PropertyDefs() {
		if propDef.Required {
			val, exists := props[propName]
			if !exists || IsEmptyValue(val) {
				errs = append(errs, &ValidationError{
					Type:     ValidationErrorRequired,
					Property: propName,
					Message:  "This field is required",
				})
			}
		}
	}

	// Validate property types
	for propName, propDef := range schema.PropertyDefs() {
		val, exists := props[propName]
		if !exists || val == nil {
			continue
		}

		// Skip empty values (IsEmptyValue) - they represent "no value".
		// For required properties, this is already reported as missing above.
		if IsEmptyValue(val) {
			continue
		}

		if err := v.validatePropertyValue(propName, &propDef, val); err != nil {
			errs = append(errs, err)
		}
	}

	return errs
}

// ValidateReadable is [Validator.ValidateEntity] for a row as one reader sees
// it. hidden names the properties withheld from that reader
// (the Redacted list of a gated row). Every finding on a hidden property is dropped:
// the redacted row holds no value there, so the check would report the field
// as missing, and the reader can neither see nor fix it. Each remaining
// property finding names its field ([Validator.FindingMessage]).
func (v Validator) ValidateReadable(id, entityType string, properties map[string]any,
	hidden []string) []*ValidationError {
	all := v.ValidateEntity(id, entityType, properties)
	out := make([]*ValidationError, 0, len(all))
	for _, e := range all {
		if e.Property != "" && slices.Contains(hidden, e.Property) {
			continue
		}
		out = append(out, &ValidationError{Type: e.Type, Property: e.Property,
			Message: v.FindingMessage(entityType, e)})
	}
	return out
}

// FindingMessage is e's message, led by the field it is about: the
// property's label, or its name when it has none (labels are not derived,
// DEC-6C1NAA). A finding on the entity as a whole keeps its message.
func (v Validator) FindingMessage(entityType string, e *ValidationError) string {
	if e.Property == "" {
		return e.Message
	}
	name := e.Property
	if def, ok := v.meta.GetEntityDef(entityType); ok {
		if p, ok := def.Properties[e.Property]; ok && p.Label != "" {
			name = p.Label
		}
	}
	return name + ": " + e.Message
}

// ValidateEntity validates an entity's type, properties, and ID prefix against the metamodel.
func (v Validator) ValidateEntity(id, entityType string, properties map[string]any) []*ValidationError {
	var errs []*ValidationError

	def, ok := v.meta.GetEntityDef(entityType)
	if !ok {
		errs = append(errs, &ValidationError{
			Type:    ValidationErrorUnknownType,
			Message: "unknown entity type: " + entityType,
		})
		return errs
	}

	// Validate properties using shared function
	errs = append(errs, v.ValidateProperties(properties, def)...)

	// Validate ID matches prefix, with case folded ([EntityDef.MatchesID]).
	if prefixes := def.GetIDPrefixes(); len(prefixes) > 0 && !def.MatchesID(id) {
		errs = append(errs, &ValidationError{
			Type:    ValidationErrorIDPrefix,
			Message: fmt.Sprintf("entity ID %s does not match any prefix for type %s: %v", id, entityType, prefixes),
		})
	}

	return errs
}

// ValidateRelationProperties validates a relation's properties against the metamodel.
func (v Validator) ValidateRelationProperties(
	relationType string, properties map[string]any,
) []*ValidationError {
	def, ok := v.meta.Relations[relationType]
	if !ok {
		return nil // Unknown type - handled elsewhere
	}

	if len(def.Properties) == 0 {
		return nil // No properties defined for this relation type
	}

	return v.ValidateProperties(properties, &def)
}

// ValidatePropertyValue validates a single property value against its definition.
// Returns a plain error for backward compatibility with existing callers.
//
// Note: The explicit nil check is required because returning a nil *ValidationError
// directly as error creates a non-nil interface with nil value (Go interface gotcha).
func (v Validator) ValidatePropertyValue(propName string, propDef *PropertyDef, val any) error {
	err := v.validatePropertyValue(propName, propDef, val)
	if err != nil {
		return err
	}
	return nil
}

// validatePropertyValue validates a single property value and returns a structured ValidationError.
//
//nolint:funlen // large switch for property type validation; splitting would reduce readability
func (v Validator) validatePropertyValue(propName string, propDef *PropertyDef, val any) *ValidationError {
	switch propDef.Type {
	case PropertyTypeString:
		if _, ok := val.(string); !ok {
			return &ValidationError{
				Type:     ValidationErrorInvalidType,
				Property: propName,
				Message:  "Must be a string",
			}
		}

	case PropertyTypeDate:
		s, ok := val.(string)
		if !ok {
			return &ValidationError{
				Type:     ValidationErrorInvalidType,
				Property: propName,
				Message:  "Must be a date string",
			}
		}
		// Use ParseDateValue to validate - it accepts the configured format plus common fallbacks
		if _, err := ParseDateValue(s, propDef); err != nil {
			format := propDef.GetDateFormat()
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  fmt.Sprintf("Invalid date (expected format: %s)", format),
			}
		}

	case PropertyTypeDatetime:
		// A datetime value is an RFC3339 instant. yaml.v3 auto-decodes an
		// unquoted timestamp scalar to time.Time, while machine-written /
		// quoted values arrive as string — accept both (RR-NY7PRB). A bare
		// date (no time-of-day) is accepted and means midnight; we do NOT
		// reject it, because after parsing "2026-07-13" and
		// "2026-07-13T00:00:00Z" are indistinguishable time.Time values
		// (RR-MYC2B6).
		switch v := val.(type) {
		case time.Time:
			// Already a valid instant.
		case string:
			if _, err := ParseDateValue(v, propDef); err != nil {
				format := propDef.GetDateFormat()
				return &ValidationError{
					Type:     ValidationErrorInvalidValue,
					Property: propName,
					Message:  fmt.Sprintf("Invalid datetime (expected format: %s)", format),
				}
			}
		default:
			return &ValidationError{
				Type:     ValidationErrorInvalidType,
				Property: propName,
				Message:  "Must be a datetime string or timestamp",
			}
		}

	case PropertyTypeInteger:
		return validateIntegerValue(propName, propDef, val)

	case PropertyTypeDecimal:
		return validateDecimalValue(propName, propDef, val)

	case PropertyTypeBoolean:
		switch v := val.(type) {
		case bool:
			// OK
		case string:
			if v != "true" && v != "false" {
				return &ValidationError{
					Type:     ValidationErrorInvalidValue,
					Property: propName,
					Message:  "Must be true or false",
				}
			}
		default:
			return &ValidationError{
				Type:     ValidationErrorInvalidType,
				Property: propName,
				Message:  "Must be a boolean",
			}
		}

	case PropertyTypeEnum:
		if propDef.Values != nil {
			s, ok := val.(string)
			if !ok {
				return &ValidationError{
					Type:     ValidationErrorInvalidType,
					Property: propName,
					Message:  "Must be a string",
				}
			}
			valid := slices.Contains(propDef.Values, s)
			if !valid {
				return &ValidationError{
					Type:     ValidationErrorInvalidValue,
					Property: propName,
					Message:  fmt.Sprintf("Invalid value (allowed: %v)", propDef.Values),
				}
			}
		}

	case PropertyTypeRrule:
		s, ok := val.(string)
		if !ok {
			return &ValidationError{
				Type:     ValidationErrorInvalidType,
				Property: propName,
				Message:  "Must be an RRULE string",
			}
		}
		if err := ValidateRrule(s); err != nil {
			// The parser's error can quote part of the rule, so only the
			// drifting-interval case, which quotes nothing, keeps its text.
			msg := "Invalid RRULE"
			if errors.Is(err, errRruleIntervalWithoutDtstart) {
				msg = err.Error()
			}
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  msg,
			}
		}

	case PropertyTypeFile:
		// File-type properties hold attachment path string(s) pointing at
		// blobs in the attachment store. With the default cap (1) the value
		// is a single string; with max > 1 it is a list of strings.
		// Structural validation is just "string(s)"; content-level checks
		// (file exists, hash matches) are the attachment store's concern.
		return validateFileValue(propName, propDef, val)

	case PropertyTypeRows:
		return v.validateRowsValue(propName, propDef, val)

	case PropertyTypeExternalRef:
		if _, err := ParseExternalRef(val); err != nil {
			return &ValidationError{
				Type:     ValidationErrorExternalRef,
				Property: propName,
				Message:  err.Error(),
			}
		}

	default:
		// Custom type (enum defined in types section)
		if customType, ok := v.meta.Types[propDef.Type]; ok {
			return validateCustomTypeValue(propName, customType, val)
		}
		return &ValidationError{
			Type:     ValidationErrorUnknownType,
			Property: propName,
			Message:  fmt.Sprintf("Unknown type %q", propDef.Type),
		}
	}

	return nil
}

// validateCustomTypeValue validates a value against a custom type's allowed values and regex validations.
// Supports both single string values and []string (multi-select).
// Returns an error combining all validation failures.
// validateFileValue checks a `file`-type property value. The value may be
// a single string path or a list of string paths regardless of the cap
// (a 1-element list is tolerated even at FileMax()==1, consistent with
// rela's permissive-storage philosophy); the list length must not exceed
// the cap. Content-level checks (the blob exists, hash matches) are the
// attachment store's concern, not this.
func validateFileValue(propName string, propDef *PropertyDef, val any) *ValidationError {
	maxCount := propDef.FileMax()

	// Coerce to a list of paths regardless of scalar/list shape so the
	// count check and item-type check share one path.
	var paths []string
	switch v := val.(type) {
	case string:
		paths = []string{v}
	case []string:
		paths = v
	case []any:
		for i, item := range v {
			s, ok := item.(string)
			if !ok {
				return &ValidationError{
					Type:     ValidationErrorInvalidType,
					Property: propName,
					Message:  fmt.Sprintf("item[%d]: must be a string (attachment path)", i),
				}
			}
			paths = append(paths, s)
		}
	default:
		return &ValidationError{
			Type:     ValidationErrorInvalidType,
			Property: propName,
			Message:  "Must be a string or list of strings (attachment path)",
		}
	}

	if len(paths) > maxCount {
		return &ValidationError{
			Type:     ValidationErrorInvalidValue,
			Property: propName,
			Message:  fmt.Sprintf("at most %d attachment(s) allowed", maxCount),
		}
	}
	return nil
}

// validateIntegerValue checks an `integer` value: an int, an integral
// float64 or a numeric string, within the declared min and max.
func validateIntegerValue(propName string, propDef *PropertyDef, val any) *ValidationError {
	var n int64
	switch v := val.(type) {
	case int:
		n = int64(v)
	case int64:
		n = v
	case float64:
		// YAML parses bare integers (count: 3) as int, but a value
		// with a fractional part (count: 3.5) arrives as float64.
		// Accept only when it is integral — silently truncating 3.5
		// to 3 would corrupt the value on a hand-edit typo.
		if math.IsInf(v, 0) {
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  "Invalid integer",
			}
		}
		if v != math.Trunc(v) {
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  "Invalid integer (must not have a fractional part)",
			}
		}
		n = saturateInt64(v)
	case string:
		i, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  "Invalid integer",
			}
		}
		n = i
	default:
		return &ValidationError{
			Type:     ValidationErrorInvalidType,
			Property: propName,
			Message:  "Must be an integer",
		}
	}
	if propDef.InRange(n) {
		return nil
	}
	// Out of range is an invalid value, which is soft: a write warns and
	// analyze reports it (TKT-BRAM1A).
	return outOfRange(propName, propDef)
}

// outOfRange is the error for a number outside propDef's declared bounds.
// Like every message here, it names the bounds and not the value.
func outOfRange(propName string, propDef *PropertyDef) *ValidationError {
	var msg string
	switch {
	case propDef.Min != nil && propDef.Max != nil:
		msg = fmt.Sprintf("Out of range (must be from %d to %d)", *propDef.Min, *propDef.Max)
	case propDef.Min != nil:
		msg = fmt.Sprintf("Out of range (must be at least %d)", *propDef.Min)
	default:
		msg = fmt.Sprintf("Out of range (must be at most %d)", *propDef.Max)
	}
	return &ValidationError{Type: ValidationErrorInvalidValue, Property: propName, Message: msg}
}

// saturateInt64 converts an integral float to int64, saturating at the
// int64 limits so a huge hand-edited value still compares as out of range.
func saturateInt64(f float64) int64 {
	switch {
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

func validateCustomTypeValue(propName string, customType CustomType, val any) *ValidationError {
	hasEnumValues := len(customType.Values) > 0
	hasValidations := len(customType.Validations) > 0

	// If no values and no validations, treat as plain string (no validation needed)
	if !hasEnumValues && !hasValidations {
		if _, ok := val.(string); !ok {
			return &ValidationError{
				Type:     ValidationErrorInvalidType,
				Property: propName,
				Message:  "Must be a string",
			}
		}
		return nil
	}

	// Build allowed values map for enum validation
	allowed := make(map[string]bool, len(customType.Values))
	for _, v := range customType.Values {
		allowed[v] = true
	}

	// Handle []string (multi-select from form submission).
	// An empty list means "no value" and is the caller's job to reject
	// via the required check — here we only validate present items.
	if list, ok := val.([]string); ok {
		// Collect all errors from all list items
		var allErrors []string
		for i, s := range list {
			if hasEnumValues && !allowed[s] {
				allErrors = append(allErrors, fmt.Sprintf("item[%d]: invalid value", i))
			}
			// Run regex validations on each item
			if err := validateRegexPatterns(propName, customType.Validations, s); err != nil {
				allErrors = append(allErrors, fmt.Sprintf("item[%d]: %s", i, err.Message))
			}
		}
		if len(allErrors) > 0 {
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  strings.Join(allErrors, "; "),
			}
		}
		return nil
	}

	// Handle []interface{} (from YAML parsing).
	// An empty list is treated as "no value" — see []string branch above.
	if list, ok := val.([]any); ok {
		// Collect all errors from all list items
		var allErrors []string
		for i, item := range list {
			s, ok := item.(string)
			if !ok {
				allErrors = append(allErrors, fmt.Sprintf("item[%d]: must be a string", i))
				continue
			}
			if hasEnumValues && !allowed[s] {
				allErrors = append(allErrors, fmt.Sprintf("item[%d]: invalid value", i))
			}
			// Run regex validations on each item
			if err := validateRegexPatterns(propName, customType.Validations, s); err != nil {
				allErrors = append(allErrors, fmt.Sprintf("item[%d]: %s", i, err.Message))
			}
		}
		if len(allErrors) > 0 {
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  strings.Join(allErrors, "; "),
			}
		}
		return nil
	}

	// Handle single string value
	s, ok := val.(string)
	if !ok {
		return &ValidationError{
			Type:     ValidationErrorInvalidType,
			Property: propName,
			Message:  "Must be a string or list of strings",
		}
	}

	// Empty string handling:
	// - For enum types: empty is not a valid value, so fail
	// - For regex-only types: empty can be skipped (let 'required' handle it)
	if s == "" {
		if hasEnumValues {
			return &ValidationError{
				Type:     ValidationErrorInvalidValue,
				Property: propName,
				Message:  fmt.Sprintf("Invalid value (allowed: %v)", customType.Values),
			}
		}
		// For regex-only types, skip validation on empty
		return nil
	}

	// Validate against enum values if present
	if hasEnumValues && !allowed[s] {
		return &ValidationError{
			Type:     ValidationErrorInvalidValue,
			Property: propName,
			Message:  fmt.Sprintf("Invalid value (allowed: %v)", customType.Values),
		}
	}

	// Run regex validations
	return validateRegexPatterns(propName, customType.Validations, s)
}

// validateRegexPatterns validates a string value against a list of regex patterns.
// Returns an error containing all failing validation messages combined.
// Uses pre-compiled regexes cached during metamodel load.
func validateRegexPatterns(propName string, validations []TypeValidation, value string) *ValidationError {
	if len(validations) == 0 {
		return nil
	}

	var failedMessages []string

	for i := range validations {
		v := &validations[i]

		// Use the pre-compiled regex from metamodel load
		re := v.Compiled()
		if re == nil {
			// Fallback: compile if not cached (shouldn't happen in normal usage)
			var err error
			re, err = regexp.Compile(v.Pattern)
			if err != nil {
				failedMessages = append(failedMessages, fmt.Sprintf("[internal] invalid pattern: %v", err))
				continue
			}
		}

		if !re.MatchString(value) {
			failedMessages = append(failedMessages, v.Error)
		}
	}

	if len(failedMessages) == 0 {
		return nil
	}

	// Combine all error messages
	message := strings.Join(failedMessages, "; ")
	return &ValidationError{
		Type:     ValidationErrorInvalidValue,
		Property: propName,
		Message:  message,
	}
}

// ParseDateValue parses a date string using the property's format.
// It tries the specified format first, then falls back to common formats
// to handle dates stored with timestamps (e.g., from YAML parsing).
func ParseDateValue(s string, propDef *PropertyDef) (time.Time, error) {
	format := propDef.GetDateFormat()

	// Try the specified format first
	if t, err := time.Parse(format, s); err == nil {
		return t, nil
	}

	// Try common fallback formats (dates may be stored with timestamps)
	fallbackFormats := []string{
		time.RFC3339,           // 2006-01-02T15:04:05Z07:00
		"2006-01-02T15:04:05Z", // ISO 8601 with Z
		"2006-01-02T15:04:05",  // ISO 8601 without timezone
		"2006-01-02",           // ISO 8601 date only
	}

	for _, f := range fallbackFormats {
		if t, err := time.Parse(f, s); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("parsing time %q: cannot parse with format %q or common fallbacks", s, format)
}

// ParseIntegerValue parses an integer from various input types. A
// float64 is accepted only when it has no fractional part — truncating
// 3.5 to 3 would silently corrupt the value (matching the integer
// property-validation rule).
func ParseIntegerValue(val any) (int, error) {
	switch v := val.(type) {
	case int:
		return v, nil
	case int64:
		return int(v), nil
	case float64:
		if v != math.Trunc(v) {
			return 0, fmt.Errorf("invalid integer %v (must not have a fractional part)", v)
		}
		return int(v), nil
	case string:
		return strconv.Atoi(v)
	default:
		return 0, fmt.Errorf("cannot parse %T as integer", val)
	}
}

// ParseBooleanValue parses a boolean from various input types
func ParseBooleanValue(val any) (bool, error) {
	switch v := val.(type) {
	case bool:
		return v, nil
	case string:
		if v == "true" {
			return true, nil
		}
		if v == "false" {
			return false, nil
		}
		return false, fmt.Errorf("invalid boolean value: %s", v)
	default:
		return false, fmt.Errorf("cannot parse %T as boolean", val)
	}
}
