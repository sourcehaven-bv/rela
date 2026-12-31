package metamodel

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	storage "github.com/Sourcehaven-BV/rela/internal/storage/raw"
	"github.com/Sourcehaven-BV/rela/internal/storage/rooted"
	"github.com/Sourcehaven-BV/rela/internal/texthazard"
)

// validTopLevelKeys are the recognized top-level keys in a metamodel YAML file.
var validTopLevelKeys = map[string]bool{
	"version":               true,
	"namespace":             true,
	"iri":                   true,
	"description":           true,
	"types":                 true,
	"entities":              true,
	"relations":             true,
	"validations":           true,
	"automations":           true,
	"includes":              true,
	"attachments":           true,
	"transforms":            true,
	"checkers":              true,
	"worlds":                true,
	"copies":                true,
	"conversions":           true,
	"task_item_conversions": true,
	"comments":              true,
	"proposals":             true,
	"piles":                 true,
	"records":               true,
	// default_world names the world a request uses when it names none
	// (TKT-7IZHP0).
	"default_world": true,
}

// knownTypos maps common misspellings to the correct key name.
var knownTypos = map[string]string{
	"entity":     "entities",
	"type":       "types",
	"relation":   "relations",
	"validation": "validations",
}

// validValidationRuleKeys are the recognized keys inside a single entry of
// the `validations:` list. An unknown key here (e.g. a mis-nested block)
// would otherwise be silently dropped by yaml.Unmarshal — the bug that let
// `relations:` gates go unevaluated (TKT-IFHO2L). Kept in sync with the
// ValidationRule struct tags by TestValidValidationRuleKeysMatchStruct.
var validValidationRuleKeys = map[string]bool{
	"name":           true,
	"description":    true,
	"entity_type":    true,
	"faces":          true,
	"per":            true,
	"when":           true,
	"then":           true,
	"when_condition": true,
	"then_condition": true,
	"content":        true,
	"relations":      true,
	"severity":       true,
	"lua":            true,
	"lua_file":       true,
	"lua_args":       true,
	"enforce":        true,
}

// Load reads and parses a metamodel from a YAML file using the given filesystem.
// If the metamodel contains an `includes:` key, included files are recursively
// loaded and merged. Include paths are resolved relative to the directory
// containing the metamodel file.
//
// The returned []string contains the absolute paths of all files that were
// read: the main metamodel.yaml path plus all include files.
func Load(path string, fs storage.FS) (*Metamodel, []string, error) {
	data, err := fs.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	return loadData(path, data, fs)
}

// loadData is [Load] for root content already read from path. Includes are
// still read through fs, relative to path.
func loadData(path string, data []byte, fs storage.FS) (*Metamodel, []string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil { // coverage-ignore: defensive: filepath.Abs only fails if os.Getwd fails; not reachable via the
		// storage.FS abstraction in tests
		return nil, nil, err
	}

	// When includes are present, parse without full validation first,
	// resolve includes, then validate the merged result.
	m, err := parseRaw(data)
	if err != nil {
		return nil, nil, err
	}
	if refuseErr := refuseAutomations(path, data); refuseErr != nil {
		return nil, nil, refuseErr
	}

	setSourceFile(m, filepath.Base(path))

	if len(m.Includes) > 0 {
		rootDir := filepath.Dir(path)
		includePaths, err := loadWithIncludes(m, path, rootDir, fs)
		if err != nil {
			return nil, nil, err
		}
		if err := expandSchema(m); err != nil {
			return nil, nil, err
		}
		// Validate the fully merged metamodel
		if err := validate(m); err != nil {
			return nil, nil, err
		}
		sourceFiles := append([]string{absPath}, includePaths...)
		return m, sourceFiles, nil
	}

	// No includes: expand and validate immediately
	if err := expandSchema(m); err != nil {
		return nil, nil, err
	}
	if err := validate(m); err != nil {
		return nil, nil, err
	}

	return m, []string{absPath}, nil
}

// LoadWithoutMigrationCheck loads a metamodel without checking for migrations.
// This is used by the migrate command itself to avoid chicken-and-egg issues.
// Returns nil if loading fails (caller should handle gracefully).
//
// The returned []string contains the absolute paths of all files that were read.
func LoadWithoutMigrationCheck(path string, fs storage.FS) (*Metamodel, []string, error) {
	data, err := fs.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}

	absPath, err := filepath.Abs(path)
	if err != nil { // coverage-ignore: defensive: filepath.Abs only fails if os.Getwd fails; not reachable via the
		// storage.FS abstraction in tests
		return nil, nil, err
	}

	m, err := parseRaw(data)
	if err != nil {
		return nil, nil, err
	}

	if len(m.Includes) > 0 {
		rootDir := filepath.Dir(path)
		includePaths, err := loadWithIncludes(m, path, rootDir, fs)
		if err != nil {
			return nil, nil, err
		}
		sourceFiles := append([]string{absPath}, includePaths...)
		// Skip validation since metamodel may be in a migration state.
		// Expansion still runs: without it the types callers see would
		// not be the ones a validated load serves.
		if err := expandSchema(m); err != nil {
			return nil, nil, err
		}
		return m, sourceFiles, nil
	}

	// Skip validation since metamodel may be in a migration state
	if err := expandSchema(m); err != nil {
		return nil, nil, err
	}
	return m, []string{absPath}, nil
}

// Parse parses and validates metamodel YAML content. Content that still
// declares `automations:` is refused, like [Load] does.
func Parse(data []byte) (*Metamodel, error) {
	m, err := parseRaw(data)
	if err != nil {
		return nil, err
	}
	if refuseErr := refuseAutomations("schema", data); refuseErr != nil {
		return nil, refuseErr
	}
	if err := expandSchema(m); err != nil {
		return nil, err
	}
	if err := validate(m); err != nil {
		return nil, err
	}
	return m, nil
}

// parseRaw parses metamodel YAML content without semantic validation.
// It performs only structural checks (YAML syntax, unknown keys, reserved types).
func parseRaw(data []byte) (*Metamodel, error) {
	var m Metamodel
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, humanizeYAMLError(err)
	}

	// Check for unknown/misspelled top-level keys
	if err := checkUnknownKeys(data); err != nil {
		return nil, err
	}

	// Check for unknown keys inside each validation rule so a mis-nested
	// block fails loudly rather than being silently dropped.
	if err := checkUnknownValidationRuleKeys(data); err != nil {
		return nil, err
	}

	// Validate custom type names don't conflict with built-in types
	for typeName := range m.Types {
		if IsBuiltinType(typeName) {
			return nil, &ReservedTypeNameError{TypeName: typeName}
		}
	}

	// Extract property order from YAML (maps lose key order during unmarshaling)
	if err := extractPropertyOrder(data, &m); err != nil { // coverage-ignore: defensive: extractPropertyOrder only
		// errors on a yaml.Node re-parse of data that already unmarshaled cleanly above
		return nil, err
	}

	// The dot is reserved for namespace prefixes (namespaces.go).
	if errs := checkDeclaredNames("", m.Types, m.Entities, m.Relations, m.Validations); len(errs) > 0 {
		return nil, &SchemaValidationError{Errors: errs}
	}

	return &m, nil
}

// extractPropertyOrder parses the YAML using yaml.Node to extract property key order
// for each entity definition. This allows WriteEntity to output properties in the
// same order as defined in the metamodel. The same pass records the declaration
// order of each type's faces and of the worlds (declorder.go).
func extractPropertyOrder(data []byte, m *Metamodel) error {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil { // coverage-ignore: defensive: same bytes already unmarshaled
		// into the Metamodel struct; a yaml.Node parse is strictly more permissive and cannot fail here
		return fmt.Errorf("parse yaml.Node for property order: %w", err)
	}

	// root is a document node, get its content
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return nil
	}

	if entitiesNode, ok := mappingValue(doc, "entities"); ok && entitiesNode.Kind == yaml.MappingNode {
		extractEntityPropertyOrder(entitiesNode, m)
		recordFaceOrder(entitiesNode, m.Entities)
		recordEntitySources(entitiesNode, "", m.Entities)
	}
	if worldsNode, ok := mappingValue(doc, "worlds"); ok && worldsNode.Kind == yaml.MappingNode {
		m.worldOrder = mappingKeys(worldsNode)
	}
	return nil
}

// extractEntityPropertyOrder extracts property order from the entities mapping node.
func extractEntityPropertyOrder(entitiesNode *yaml.Node, m *Metamodel) {
	// Iterate over entity definitions
	for i := 0; i < len(entitiesNode.Content)-1; i += 2 {
		entityNameNode := entitiesNode.Content[i]
		entityDefNode := entitiesNode.Content[i+1]

		entityName := entityNameNode.Value
		entityDef, ok := m.Entities[entityName]
		if !ok || entityDefNode.Kind != yaml.MappingNode {
			continue
		}

		// Find the "properties" key within this entity definition
		for j := 0; j < len(entityDefNode.Content)-1; j += 2 {
			keyNode := entityDefNode.Content[j]
			valueNode := entityDefNode.Content[j+1]
			if keyNode.Value == "properties" && valueNode.Kind == yaml.MappingNode {
				// Extract property names in order
				order := make([]string, 0, (len(valueNode.Content)-1)/2+1)
				for k := 0; k < len(valueNode.Content)-1; k += 2 {
					propNameNode := valueNode.Content[k]
					order = append(order, propNameNode.Value)
				}
				entityDef.PropertyOrder = order
				m.Entities[entityName] = entityDef
				break
			}
		}
	}
}

// validate performs structural and semantic validation on a fully assembled metamodel.
func validate(m *Metamodel) error {
	// Validate entity definitions (returns hard errors for structural issues)
	if err := validateEntityStructure(m); err != nil {
		return err
	}

	// Collect semantic validation errors so users see all problems at once
	var validationErrors []string

	if len(m.Entities) == 0 {
		validationErrors = append(validationErrors, "metamodel has no entity types defined")
	}

	validationErrors = append(validationErrors, validateReservedNames(m)...)
	validationErrors = append(validationErrors, validateManagedReferences(m)...)
	validationErrors = append(validationErrors, validateCustomTypes(m)...)
	validationErrors = append(validationErrors, validateEntitySemantics(m)...)
	validationErrors = append(validationErrors, validateRelationReferences(m)...)
	validationErrors = append(validationErrors, validateRelationProperties(m)...)
	validationErrors = append(validationErrors, validateRelationInverses(m)...)
	validationErrors = append(validationErrors, validateRelationOrderable(m)...)
	validationErrors = append(validationErrors, validateRelationScope(m)...)
	validationErrors = append(validationErrors, validateRelationOwning(m)...)
	validationErrors = append(validationErrors, validateRowRefs(m)...)
	validationErrors = append(validationErrors, validateRelationWithin(m)...)
	validationErrors = append(validationErrors, validateTransforms(m)...)
	validationErrors = append(validationErrors, validateCheckers(m)...)
	validationErrors = append(validationErrors, validateAttachments(m)...)
	validationErrors = append(validationErrors, validateCopies(m)...)
	validationErrors = append(validationErrors, validateConversions(m)...)
	validationErrors = append(validationErrors, validateTaskItemConversions(m)...)
	validationErrors = append(validationErrors, validateWorlds(m)...)
	validationErrors = append(validationErrors, validateDefaultWorld(m)...)
	validationErrors = append(validationErrors, validateDeclOrder(m)...)
	validationErrors = append(validationErrors, validateQueryScopes(m)...)
	validationErrors = append(validationErrors, validateValidationFaces(m)...)
	validationErrors = append(validationErrors, validateValidationPer(m)...)
	validationErrors = append(validationErrors, validateValidationRelations(m)...)
	validationErrors = append(validationErrors, validateValidationEnforce(m)...)
	validationErrors = append(validationErrors, validateExternalRefs(m)...)
	validationErrors = append(validationErrors, validateSequenceFaces(m)...)
	validationErrors = append(validationErrors, validateComments(m)...)
	validationErrors = append(validationErrors, validateProposals(m)...)
	validationErrors = append(validationErrors, validatePiles(m)...)
	validationErrors = append(validationErrors, validateRecords(m)...)

	if len(validationErrors) > 0 {
		return &SchemaValidationError{Errors: validationErrors}
	}

	return nil
}

// validateEntityStructure checks for hard structural errors in entity definitions
// (reserved names, whitespace, conflicting IDs) and builds the alias map.
// Returns immediately on the first error found.
func validateEntityStructure(m *Metamodel) error {
	m.aliasMap = make(map[string]string)

	for name, def := range m.Entities {
		if def.IDType != "" && def.IDType != IDTypeShort && def.IDType != IDTypeSequential && def.IDType != IDTypeManual {
			return &InvalidIDTypeError{EntityType: name, IDType: def.IDType}
		}
		if def.IDCaps != "" && def.IDCaps != IDCapsUpper && def.IDCaps != IDCapsLower {
			return &InvalidIDCapsError{EntityType: name, IDCaps: def.IDCaps}
		}

		for propName := range def.Properties {
			trimmedName := strings.TrimSpace(propName)
			if trimmedName != propName {
				return &WhitespacePropertyError{EntityType: name, PropertyName: propName}
			}
			if ReservedPropertyNames[propName] {
				return &ReservedPropertyError{EntityType: name, PropertyName: propName}
			}
		}

		if def.IDPrefix != "" && len(def.IDPrefixes) > 0 {
			return &ConflictingIDPrefixError{EntityType: name}
		}
		for _, prefix := range def.GetIDPrefixes() {
			if err := ValidateIDPrefix(prefix); err != nil {
				return &InvalidIDPrefixError{EntityType: name, Prefix: prefix, Reason: err.Error()}
			}
		}

		m.aliasMap[strings.ToLower(name)] = name
		for _, alias := range def.Aliases {
			m.aliasMap[strings.ToLower(alias)] = name
		}
	}

	return nil
}

// validateEntitySemantics collects semantic warnings/errors about entity definitions
// (missing labels, properties, ID prefixes, unknown types).
func validateEntitySemantics(m *Metamodel) []string {
	var errs []string

	entityNames := slices.Sorted(maps.Keys(m.Entities))
	for _, name := range entityNames {
		def := m.Entities[name]

		// The entity-type name is interpolated into backend DDL by the
		// derived-schema reconciler (`... WHERE type = '<type>'`), so it must
		// use the safe character set for the same DDL-injection reason as
		// property names (TKT-3Q0GP1).
		if err := ValidateSchemaName(name); err != nil {
			errs = append(errs, fmt.Sprintf("entity %v", err))
		}

		// "@" additionally separates a type from a content state in an ACL
		// write grant (`page@draft`, TKT-DN37J2). A type name carrying one
		// makes that grant ambiguous in BOTH directions: a grant on a type
		// named `a@b` stops matching it, and starts matching a different
		// type named `a`. The second is a cross-type privilege escalation.
		//
		// Rejected here rather than in ValidateSchemaName because that is
		// shared with property names, which are not grant subjects and have
		// no reason to lose a legal character.
		if strings.Contains(name, "@") {
			errs = append(errs, fmt.Sprintf(
				"entity %q: entity type names must not contain '@' — it separates "+
					"a type from a content state in ACL write grants (page@draft), "+
					"so a type name carrying one makes those grants ambiguous", name))
		}

		// The plural names the type's directory under entities/ (and its URL
		// segment), so it must be one plain directory name. Checked here so a
		// schema or Configure save fails validation before a store sees it.
		errs = append(errs, validatePluralSegment(name, def)...)

		if def.Label == "" {
			errs = append(errs, fmt.Sprintf("entity %q: missing 'label'", name))
		}
		if len(def.Properties) == 0 {
			errs = append(errs, fmt.Sprintf("entity %q: no properties defined", name))
		}
		idType := def.GetIDType()
		if (idType == IDTypeSequential || idType == IDTypeShort) && def.IDPrefix == "" && len(def.IDPrefixes) == 0 {
			errs = append(errs, fmt.Sprintf(
				"entity %q: no ID prefix defined (set 'id_prefix' or 'id_prefixes', or use 'id_type: manual')", name))
		}
		if def.IDCaps != "" && def.GetIDType() != IDTypeShort {
			errs = append(errs, fmt.Sprintf(
				"entity %q: 'id_caps' has no effect (only applies to 'id_type: short')", name))
		}

		errs = append(errs, validatePropertyDefs(fmt.Sprintf("entity %q", name), def.Properties, m, nil, true)...)

		errs = append(errs, validateDefaultSort(name, def)...)

		errs = append(errs, validateDisplayProperty(name, def)...)

		errs = append(errs, validateNotice(name, def)...)
	}

	return append(errs, validateUniquePlurals(m)...)
}

// MaxNoticeLen is the longest [TypeDocs.Notice], in characters. A notice is
// one sentence or two in a banner, not a text.
const MaxNoticeLen = 500

// validateNotice refuses a notice that is padded, too long or holds a display
// hazard (see [texthazard.Find]), such as a line break or a bidi control,
// which could hide or reorder the text every reader of the type sees.
// expandVariants runs it on abstract types too, whose notice is served even
// when every variant replaces it.
func validateNotice(name string, def EntityDef) []string {
	switch {
	case def.Notice == "":
		return nil
	case strings.TrimSpace(def.Notice) != def.Notice:
		return []string{def.describe(name) + ": notice has leading or trailing spaces"}
	case utf8.RuneCountInString(def.Notice) > MaxNoticeLen:
		return []string{fmt.Sprintf("%s: notice is longer than %d characters", def.describe(name), MaxNoticeLen)}
	}
	if r, bad := texthazard.Find(def.Notice); bad {
		return []string{fmt.Sprintf("%s: notice contains the invisible or control character %U", def.describe(name), r)}
	}
	return nil
}

// validatePluralSegment rejects a plural that cannot serve as one
// directory name under entities/, such as "../relations". The message
// says whether the author wrote the plural or it came from the type name,
// because in the second case there is no plural: line to fix.
func validatePluralSegment(name string, def EntityDef) []string {
	plural := def.GetPlural(name)
	err := rooted.ValidateDirSegment(plural)
	if err == nil {
		return nil
	}
	if def.Plural != "" {
		return []string{fmt.Sprintf("entity %q: plural %q is not a usable directory name: %v", name, plural, err)}
	}
	return []string{fmt.Sprintf(
		"entity %q: the plural %q derived from the type name is not a usable directory name: %v; set plural: explicitly",
		name, plural, err)}
}

// validateUniquePlurals rejects two entity types with the same plural,
// compared without case. Both would store their files in one directory
// (the default macOS and Windows filesystems ignore case), and a markdown
// project would read every file in it back as one of the two types.
func validateUniquePlurals(m *Metamodel) []string {
	var errs []string
	owner := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(m.Entities)) {
		def := m.Entities[name]
		plural := def.GetPlural(name)
		folded := strings.ToLower(plural)
		if other, ok := owner[folded]; ok {
			errs = append(errs, fmt.Sprintf(
				"entity %q: plural %q is also the plural of entity %q (case is ignored); each type needs its own",
				name, plural, other))
			continue
		}
		owner[folded] = name
	}
	return errs
}

// validateDisplayProperty enforces the contract on EntityDef.DisplayProperty:
// when set, the value must (a) have no leading/trailing whitespace,
// (b) reference a defined property on the entity, (c) not be list-typed,
// and (d) be of a scalar type that renders meaningfully as a display
// name (string, integer, boolean, enum). Empty (omitted, null, or "")
// is allowed — GetPrimaryProperty falls back to the autoderivation.
//
// Errors accumulate so the author sees every problem in one load
// (matches the validator's accumulating style). Both the whitespace
// and the missing-property diagnostics list the available property
// names so the fix is obvious.
//
// Type restriction rationale: date/file/rrule values surface in YAML
// frontmatter as time.Time / structured shapes that don't have a
// useful default string rendering ("2026-04-25 00:00:00 +0000 UTC" is
// rarely what an author wants). list-typed properties render lists
// like "[a b c]" or "[]". Restrict at load time so the runtime
// fallback in DisplayTitle stays simple. See review-responses RR-AVOMV,
// RR-IG4JJ, RR-MPE9Y, RR-KTWG9.
func validateDisplayProperty(entityName string, def EntityDef) []string {
	dp := def.DisplayProperty
	if dp == "" {
		return nil
	}

	available := strings.Join(slices.Sorted(maps.Keys(def.Properties)), ", ")

	var errs []string
	if dp != strings.TrimSpace(dp) {
		errs = append(errs, fmt.Sprintf(
			"entity %q: display_property %q has leading or trailing whitespace (have: %s)",
			entityName, dp, available))
		// Don't continue with property-existence/type checks on a
		// value whose user-meant form we can't be sure of.
		return errs
	}

	// A template (contains `{`) references properties via `{name}`
	// placeholders. Each named property is checked exactly as a bare-name
	// display_property would be.
	if isDisplayTemplate(dp) {
		names, err := parseDisplayTemplate(dp)
		if err != nil {
			return append(errs, fmt.Sprintf("entity %q: display_property: %s", entityName, err))
		}
		for _, name := range names {
			errs = append(errs, validateDisplayPropertyRef(entityName, dp, name, def.Properties, available)...)
		}
		return errs
	}

	return append(errs, validateDisplayPropertyRef(entityName, dp, dp, def.Properties, available)...)
}

// validateDisplayPropertyRef checks that a single property referenced by a
// display_property (bare name or template placeholder) exists and has a type
// that renders meaningfully as a display name. dp is the whole
// display_property value (for the error message); name is the referenced
// property. See validateDisplayProperty for the type-restriction rationale.
func validateDisplayPropertyRef(
	entityName, dp, name string, props map[string]PropertyDef, available string,
) []string {
	prop, ok := props[name]
	if !ok {
		return []string{fmt.Sprintf(
			"entity %q: display_property %q references undefined property %q (have: %s)",
			entityName, dp, name, available)}
	}

	var errs []string
	if prop.List {
		errs = append(errs, fmt.Sprintf(
			"entity %q: display_property %q references list-typed property %q; lists cannot render as a display name",
			entityName, dp, name))
	}

	// Allow string (default), integer, boolean, enum, custom enum-like
	// types defined elsewhere. Reject the structured types whose default
	// rendering is unhelpful.
	switch prop.Type {
	case PropertyTypeDate, PropertyTypeDatetime, PropertyTypeFile, PropertyTypeRrule, PropertyTypeExternalRef:
		errs = append(errs, fmt.Sprintf(
			"entity %q: display_property %q references property %q of type %q; "+
				"only string, integer, boolean, or enum types render as display names",
			entityName, dp, name, prop.Type))
	}

	return errs
}

// validateDefaultSort checks default_sort entries for an entity definition.
func validateDefaultSort(entityName string, def EntityDef) []string {
	var errs []string
	for i, ss := range def.DefaultSort {
		if ss.Property == "" {
			errs = append(errs, fmt.Sprintf(
				"entity %q: default_sort[%d] has no property specified", entityName, i))
			continue
		}
		// "id" and "modified" are virtual sort properties
		if ss.Property != "id" && ss.Property != "modified" {
			if _, ok := def.Properties[ss.Property]; !ok {
				errs = append(errs, fmt.Sprintf(
					"entity %q: default_sort references unknown property %q", entityName, ss.Property))
			}
		}
		if ss.Direction != "" && ss.Direction != "asc" && ss.Direction != "desc" {
			errs = append(errs, fmt.Sprintf(
				"entity %q: default_sort[%d] has invalid direction %q (use \"asc\" or \"desc\")",
				entityName, i, ss.Direction))
		}
	}
	return errs
}

// validateCustomTypes validates custom type definitions, compiles regex patterns,
// and stores the compiled regexes for use during validation.
func validateCustomTypes(m *Metamodel) []string {
	var errs []string

	typeNames := slices.Sorted(maps.Keys(m.Types))
	for _, typeName := range typeNames {
		customType := m.Types[typeName]

		for i := range customType.Validations {
			validation := &customType.Validations[i]

			if validation.Pattern == "" {
				errs = append(errs, fmt.Sprintf(
					"type %q: validation[%d] has empty pattern", typeName, i))
				continue
			}
			if validation.Error == "" {
				errs = append(errs, fmt.Sprintf(
					"type %q: validation[%d] has empty error message", typeName, i))
			}

			re, err := regexp.Compile(validation.Pattern)
			if err != nil {
				errs = append(errs, fmt.Sprintf(
					"type %q: validation[%d] has invalid regex pattern %q: %v",
					typeName, i, validation.Pattern, err))
			} else {
				// Cache the compiled regex for use during validation
				validation.SetCompiled(re)
			}
		}

		// Write back the modified type with compiled regexes
		m.Types[typeName] = customType
	}

	return errs
}

// validateRelationReferences checks that all entity types referenced in relations exist.
func validateRelationReferences(m *Metamodel) []string {
	var errs []string

	relNames := slices.Sorted(maps.Keys(m.Relations))
	for _, name := range relNames {
		rel := m.Relations[name]
		// A relation with no 'from' or no 'to' types is meaningless: no
		// entity can ever be a valid source/target, so any cardinality
		// constraint on it is a silent no-op. Reject at load (likely a
		// typo or an omitted field) rather than letting it pass quietly.
		if len(rel.From) == 0 {
			errs = append(errs, fmt.Sprintf(
				"relation %q: must declare at least one 'from' entity type", name))
		}
		if len(rel.To) == 0 {
			errs = append(errs, fmt.Sprintf(
				"relation %q: must declare at least one 'to' entity type", name))
		}
		for _, fromType := range rel.From {
			if _, ok := m.Entities[fromType]; !ok {
				errs = append(errs, fmt.Sprintf(
					"relation %q: references unknown entity type %q in 'from'", name, fromType))
			}
		}
		for _, toType := range rel.To {
			if _, ok := m.Entities[toType]; !ok {
				errs = append(errs, fmt.Sprintf(
					"relation %q: references unknown entity type %q in 'to'", name, toType))
			}
		}
	}

	return errs
}

// validateRelationInverses enforces the cross-relation uniqueness
// rules on `inverse:` declarations and, on success, populates
// `m.inverseOwners` for O(1) runtime lookup.
//
// Two failure modes are rejected:
//
//   - Two unrelated canonical relations declare the same `inverse:` ID.
//     Without this guard, a consumer that resolves a body key by
//     inverse name would pick non-deterministically across runs
//     (Go map iteration is randomized).
//   - A relation declares `inverse: X` where `X` is also the name of
//     a separate canonical relation. The lookup precedence would be
//     ambiguous: canonical first wins by convention, but the
//     metamodel author likely didn't intend the shadowing.
//
// Symmetric self-inverse (`symmetric: true` AND `inverse.id == relType`)
// is the one allowed case where a name appears in both maps — it
// describes a single relation that is its own inverse.
//
// If any violation is found, `inverseOwners` is left nil so callers
// surface a clear "metamodel did not pass validation" failure rather
// than reading a partially populated map.
func validateRelationInverses(m *Metamodel) []string {
	var errs []string
	owners := make(map[string]string, len(m.Relations))

	for _, relType := range slices.Sorted(maps.Keys(m.Relations)) {
		rel := m.Relations[relType]
		if rel.Inverse == nil || rel.Inverse.ID == "" {
			continue
		}
		inv := rel.Inverse.ID

		// Symmetric self-inverse is the only allowed name overlap.
		isSelfSymmetric := rel.Symmetric && inv == relType

		if existing, ok := owners[inv]; ok {
			errs = append(errs, fmt.Sprintf(
				"inverse_name_collision: relations %q and %q both declare inverse %q "+
					"(each inverse name must be unique across the metamodel; "+
					"rename one of the `inverse:` values or remove the duplicate)",
				existing, relType, inv))
			continue
		}

		if _, shadowsCanonical := m.Relations[inv]; shadowsCanonical && !isSelfSymmetric {
			errs = append(errs, fmt.Sprintf(
				"inverse_shadows_canonical: relation %q declares inverse %q which is also the name of canonical relation %q "+
					"(rename the inverse to a unique name; "+
					"for a self-inverse, set `symmetric: true` on the canonical relation and use its own name as inverse)",
				relType, inv, inv))
			continue
		}

		owners[inv] = relType
	}

	if len(errs) == 0 {
		m.inverseOwners = owners
	}
	return errs
}

// validateRelationProperties validates property definitions on relation types.
// Reserved property names for relations are: from, relation, to (used in YAML frontmatter).
func validateRelationProperties(m *Metamodel) []string {
	errs := make([]string, 0)

	// Reserved property names for relations
	reservedRelProps := map[string]bool{
		"from":     true,
		"relation": true,
		"to":       true,
	}

	relNames := slices.Sorted(maps.Keys(m.Relations))
	for _, name := range relNames {
		rel := m.Relations[name]
		errs = append(errs, validatePropertyDefs(fmt.Sprintf("relation %q", name), rel.Properties, m, reservedRelProps, false)...)
		// Forbid users from declaring the managed order properties explicitly:
		// rela owns these names, and a user-supplied PropertyDef would conflict
		// with the auto-assigned float values written by the entity manager.
		if _, ok := rel.Properties[OrderPropertyOut]; ok {
			errs = append(errs, fmt.Sprintf(
				"relation %q: property %q is managed by rela and cannot be declared", name, OrderPropertyOut))
		}
		if _, ok := rel.Properties[OrderPropertyIn]; ok {
			errs = append(errs, fmt.Sprintf(
				"relation %q: property %q is managed by rela and cannot be declared", name, OrderPropertyIn))
		}
	}

	return errs
}

// validateRelationOrderable rejects relation types that declare an Orderable
// value outside the allowed enum, or that combine Orderable with Symmetric
// (which has no meaningful semantics — a symmetric relation has only one
// edge between any pair of entities, so "ordering" is undefined).
func validateRelationOrderable(m *Metamodel) []string {
	var errs []string

	for _, name := range slices.Sorted(maps.Keys(m.Relations)) {
		rel := m.Relations[name]
		if !rel.Orderable.IsValid() {
			errs = append(errs, fmt.Sprintf(
				"relation %q: invalid orderable value %q (allowed: outgoing, incoming, both)",
				name, string(rel.Orderable)))
			continue
		}
		if rel.Orderable != OrderableNone && rel.Symmetric {
			errs = append(errs, fmt.Sprintf(
				"relation %q: orderable cannot be combined with symmetric — symmetric relations have no canonical direction to order",
				name))
		}
	}

	return errs
}

// validateRelationScope rejects unknown `scope:` values on relation
// types (TKT-DOFYR1). Absent means identity — the safe default that
// keeps a faceless project byte-identical.
func validateRelationScope(m *Metamodel) []string {
	var errs []string
	for _, name := range slices.Sorted(maps.Keys(m.Relations)) {
		rel := m.Relations[name]
		if !rel.Scope.IsValid() {
			errs = append(errs, fmt.Sprintf(
				"relation %q: invalid scope value %q (allowed: identity, content)",
				name, string(rel.Scope)))
		}
	}
	return errs
}

// validateRelationOwning rejects `owning:` combinations that have no single
// owner to resolve (TKT-QO14GB). A symmetric edge has no direction, so no side
// is the owner. `max_incoming` above one would admit a second owner. A faced
// type is refused on either end in this first version: an owner's cascade and
// an owned entity's redirect would each have to choose a face, and neither
// has a rule for that yet.
func validateRelationOwning(m *Metamodel) []string {
	var errs []string
	for _, name := range slices.Sorted(maps.Keys(m.Relations)) {
		rel := m.Relations[name]
		if !rel.Owning {
			continue
		}
		if rel.Symmetric {
			errs = append(errs, fmt.Sprintf(
				"relation %q: owning cannot be combined with symmetric — a symmetric relation has no owning side",
				name))
		}
		if rel.MaxIncoming != nil && *rel.MaxIncoming > 1 {
			errs = append(errs, fmt.Sprintf(
				"relation %q: owning allows one owner, but max_incoming is %d",
				name, *rel.MaxIncoming))
		}
		seen := make(map[string]bool)
		for _, typeName := range append(append([]string{}, rel.From...), rel.To...) {
			if seen[typeName] {
				continue
			}
			seen[typeName] = true
			if def, ok := m.Entities[typeName]; ok && len(def.Faces) > 0 {
				errs = append(errs, fmt.Sprintf(
					"relation %q: owning is not supported on type %q, which declares faces",
					name, typeName))
			}
		}
	}
	return errs
}

// validateWorlds checks the `worlds:` declarations (TKT-WAV8XP, design
// doc §4.1). Every check here is a LOAD-TIME refusal, not a warning:
// a world that resolves wrongly shows the wrong face of a document, and
// the whole feature exists to make that impossible.
//
// The load-bearing one is the mandatory `otherwise:` — a silent fallback
// is exactly the leak this feature prevents (a `published` world quietly
// showing a draft face), so the absent value is rejected rather than
// defaulted in either direction.
func validateWorlds(m *Metamodel) []string {
	var errs []string
	for _, worldName := range slices.Sorted(maps.Keys(m.Worlds)) {
		world := m.Worlds[worldName]
		if strings.EqualFold(worldName, DefaultWorldName) {
			// Case-folded: YAML keys are case-sensitive but humans are not,
			// and a `Default:` world that silently coexists with the implicit
			// one is a confusion with no upside.
			errs = append(errs, fmt.Sprintf(
				"world %q: the name is reserved — it names the world rela generates for a project "+
					"that declares none, and cannot be declared",
				worldName))
		}
		if err := ValidateSchemaName(worldName); err != nil {
			// The empty name is the one THIS check catches that matters: it
			// would make a lookup with an unpopulated name succeed and
			// return a real, non-default world — the inverse of the
			// fail-closed rule.
			//
			// It is NOT the whole story, and this comment used to imply it
			// was. ValidateSchemaName is a blocklist tuned for type and
			// property names, so it still admits `/`, `%`, `?`, `&`, `#`,
			// `..` and internal spaces — all hostile in the `?world=` /
			// `--world` / `acl.yaml` contexts a world name reaches. The
			// strict allowlist lives in internal/worlds.validateWorldNames,
			// because that grammar is entity.ParseFace's and
			// internal/metamodel may not import internal/entity (arch-lint).
			// Both run at load; this one first, for the better message on a
			// blank name.
			errs = append(errs, fmt.Sprintf("world %q: invalid name: %v", worldName, err))
		}
		if len(world.Select) == 0 && len(world.Overrides) == 0 {
			// Forgetting `select:` (or slipping its indentation) is a likelier
			// typo than a bad face name, and it resolves EVERY faced
			// entity through `otherwise:` alone — a world that shows nothing.
			// It fails safe but silently, so it is rejected rather than left
			// to be diagnosed as "the published site is empty".
			errs = append(errs, fmt.Sprintf(
				"world %q: declares neither `select:` nor `overrides:` — every entity whose type "+
					"declares faces would resolve through `otherwise:` alone, which is a world "+
					"that shows nothing. Name the state(s) this world selects",
				worldName))
		}
		if !world.Otherwise.IsValid() {
			errs = append(errs, fmt.Sprintf(
				"world %q: `otherwise:` is required and must be %q or %q (got %q) — it decides what "+
					"happens to an entity whose type declares faces the world does not select, and "+
					"defaulting it silently is how a published world ends up showing a draft",
				worldName, OtherwiseExclude, OtherwiseDefault, string(world.Otherwise)))
		}
		errs = append(errs, validateWorldChains(m, worldName, world)...)
		errs = append(errs, validateWorldEdits(m, worldName, world)...)
		errs = append(errs, validateWorldCreate(m, worldName, world)...)
		errs = append(errs, validateWorldPrimaryFor(m, worldName, world)...)
		errs = append(errs, validateWorldOnAbsent(m, worldName, world)...)
		if world.Hidden && worldName == EffectiveDefaultWorld(m) {
			// A bare URL lands in the default world, so a switcher that left
			// it out would not list the world on screen, and a reader who
			// switched away would have no entry to switch back to.
			errs = append(errs, fmt.Sprintf(
				"world %q: `hidden: true` is not allowed on the default world — a request without "+
					"`?world=` lands in it, so the switcher must be able to show it. Hide another "+
					"world, or set `default_world:` to a world that is not hidden",
				worldName))
		}
	}
	errs = append(errs, validateFacePrimacy(m)...)
	return errs
}

// validateWorldOnAbsent checks that `on_absent.redirect` names a world a
// reader can be sent to: a declared one. `default` is not one, because no
// default world is generated beside declared worlds (TKT-7IZHP0 D11). A
// redirect to an undeclared name would be a 400 on arrival, and a redirect
// chain that returns to a world it has already visited would bounce the
// browser between them for an entity absent from all of them — both are load
// errors, not runtime surprises. The chain is walked from this world, so
// `a → b → a` is reported on both `a` and `b`, naming the loop.
func validateWorldOnAbsent(m *Metamodel, worldName string, world WorldDef) []string {
	target := world.OnAbsent.Redirect
	if target == "" {
		return nil
	}
	if err := CheckWorldName(m, target); err != nil {
		return []string{fmt.Sprintf("world %q: `on_absent.redirect`: %v", worldName, err)}
	}
	chain := []string{worldName}
	seen := map[string]bool{worldName: true}
	for next := target; next != ""; next = m.Worlds[next].OnAbsent.Redirect {
		chain = append(chain, next)
		if seen[next] {
			return []string{fmt.Sprintf(
				"world %q: `on_absent.redirect` loops (%s), which would redirect forever",
				worldName, strings.Join(chain, " → "))}
		}
		seen[next] = true
	}
	return nil
}

// validateWorldPrimaryFor checks that every face a world claims in
// `primary_for:` is one this world actually HEADS (TKT-MFVH03).
//
// The key may only CONFIRM the compiled chains, never contradict them. A world
// declaring itself primary for a face it does not lead would make the
// face-switcher navigate somewhere the face is not primary — the affordance
// that lies. Refusing at load is the same discipline `edits:` and the chain
// names already get: a resolution mistake is not something to discover from a
// wrong-looking page.
func validateWorldPrimaryFor(m *Metamodel, worldName string, world WorldDef) []string {
	var errs []string
	for _, face := range world.PrimaryFor {
		if headsFaceForSomeType(m, world, face) {
			continue
		}
		errs = append(errs, fmt.Sprintf(
			"world %q: `primary_for: %s` names a face this world does not head — "+
				"`primary_for:` breaks a tie between worlds that ALREADY lead a face, "+
				"it cannot make a world primary for one it only falls back to. "+
				"Put %q at the front of `select:` (or of the type's `overrides:` chain) "+
				"if this world should serve it",
			worldName, face, face))
	}
	return errs
}

// headsFaceForSomeType reports whether world leads with face for at least one
// entity type — its own `select:` chain, or any per-type `overrides:` chain.
//
// "For SOME type" rather than "for every type" because `overrides:` makes
// headship per (type, face): a world may head `en` for `guide` via an override
// while its `select:` leads with something else entirely. Claiming primacy is
// legitimate as long as there is a type the claim is true for.
func headsFaceForSomeType(_ *Metamodel, world WorldDef, face string) bool {
	if len(world.Select) > 0 && world.Select[0] == face {
		return true
	}
	for _, chain := range world.Overrides {
		if len(chain) > 0 && chain[0] == face {
			return true
		}
	}
	return false
}

// sortedPrimacyKeys orders the (entityType, face) pairs so a schema with more
// than one ambiguity reports them in a stable order — a load error that
// reshuffles between runs is one an operator cannot diff.
func sortedPrimacyKeys[V any](m map[primacyKey]V) []primacyKey {
	out := make([]primacyKey, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b primacyKey) int {
		return cmp.Or(
			cmp.Compare(a.entityType, b.entityType),
			cmp.Compare(a.face, b.face),
		)
	})
	return out
}

// primacyKey identifies one (entity type, face) pair — the granularity at which
// headship is decided. Per type because `overrides:` makes the answer per type;
// per face because a face is what a reader asks to be taken to.
//
// Deliberately NOT keyed by `otherwise:` as well. See [validateFacePrimacy] for
// why that split made the rule miss the ties it exists to catch.
type primacyKey struct{ entityType, face string }

// validateFacePrimacy rejects an UNDECLARED tie between worlds that lead the
// same face for a type (TKT-MFVH03).
//
// Without this the face-switcher answered "which world serves this face" by map
// iteration order — insertion order, a property of how the config serialized
// rather than of what the operator meant, and liable to change when an
// unrelated world was added or renamed. That is the same silent key-order
// failure `bare_face:` was introduced to remove on the face side.
//
// # What counts as a tie
//
// Sharing a chain HEAD for a type IS the tie. Two worlds that lead the same
// face serve a reader asking for that face the same row, so "which one does the
// face-switch mean" has no answer in the chains and the operator has to say it
// with `primary_for:`.
//
// This rule used to key the tie on `otherwise:` as well, exempting a pair that
// led one face while resolving its ABSENCE differently — a `published` world
// (otherwise: exclude, absence is the publication bit) beside a lenient sibling
// (otherwise: default, substitute instead of vanishing).
//
// The exemption asked the wrong question of the right key. `otherwise:` decides
// what a world does with an entity that has NONE of the faces it names, and the
// loop below reaches this rule only for a face the type DECLARES and both
// worlds LEAD. A reader switching to a face is asking about an entity that HAS
// it, where the chain head decides and `otherwise:` is never consulted — so
// both worlds hand back the same row, and the parameter the exemption turned on
// cannot tell them apart on the one question the face-switch asks. Splitting
// the key by it turned one genuine ambiguity into two halves that each looked
// unambiguous, and the client's face-to-world lookup then found two heads, no
// claimant, and gave up on a schema that had loaded clean.
//
// This argument is about which ROW a reader is served, and it does not rest on
// how the two worlds treat entities lacking the face — those differ, observably
// and by design, and nothing here narrows that. (BUG-HC6I2T removed the
// requirement that a named face carry a zero-coordinate row, which makes the
// two `otherwise:` values coincide for a type whose rows are ALL faced. That is
// a corroborating aside, not the reason: a type may still hold bare rows —
// written before `faces:` was declared, or by a raw-store path — and
// `prototypes/perf/project` is an in-tree fixture where they do, so its
// `editorial` world genuinely takes the fallback arm.)
//
// The consumer this serves is a TOTAL face-to-world function: every (type,
// face) some world heads resolves to exactly one world, or the schema does not
// load. A caller may then name the world serving a face without a fallback for
// "the schema was ambiguous" — see `worldForFace` in the web app's schema store.
//
// Failing the LOAD rather than picking is deliberate and matches the rest of
// this file: a schema whose resolution is ambiguous is a schema whose author
// has not yet decided, and the decision is cheap to write down.
func validateFacePrimacy(m *Metamodel) []string {
	// (entityType, face) -> worlds heading it, in sorted order for a stable
	// message.
	heads := map[primacyKey][]string{}
	claimed := map[primacyKey][]string{}

	for _, worldName := range slices.Sorted(maps.Keys(m.Worlds)) {
		world := m.Worlds[worldName]
		for _, typeName := range slices.Sorted(maps.Keys(m.Entities)) {
			chain := world.Select
			if o, ok := world.Overrides[typeName]; ok {
				chain = o
			}
			if len(chain) == 0 {
				continue
			}
			// Only a type that DECLARES the face can be served it, so a
			// world's chain head is irrelevant to types that never have it.
			def := m.Entities[typeName]
			if _, declared := def.Faces[chain[0]]; !declared {
				continue
			}
			// Keyed by the HEAD alone. `otherwise:` deliberately does not
			// participate — see the doc above.
			k := primacyKey{typeName, chain[0]}
			heads[k] = append(heads[k], worldName)
			for _, claim := range world.PrimaryFor {
				if claim == chain[0] {
					claimed[k] = append(claimed[k], worldName)
				}
			}
		}
	}

	var errs []string
	for _, k := range sortedPrimacyKeys(heads) {
		worlds := heads[k]
		if len(worlds) < 2 {
			continue
		}
		switch len(claimed[k]) {
		case 1:
			// Exactly one world claimed it: the tie is resolved.
		case 0:
			errs = append(errs, fmt.Sprintf(
				"entity %q: worlds %s all lead with face %q, so which one serves it is ambiguous. "+
					"Add `primary_for: [%s]` to the world that should own the face-switch to it",
				k.entityType, strings.Join(worlds, ", "), k.face, k.face))
		default:
			errs = append(errs, fmt.Sprintf(
				"entity %q: worlds %s each claim `primary_for: %s`, but a face has one canonical "+
					"home — remove the claim from all but one",
				k.entityType, strings.Join(claimed[k], ", "), k.face))
		}
	}
	return errs
}

// validateWorldChains checks that every coordinate a world selects — in
// its global chain or a per-type override — is declared by the types it
// can apply to, and that override keys name real entity types.
//
// A world's global `select` naming a coordinate some types do not declare
// is NORMAL, not an error: that is resolution rule 3, which `otherwise:`
// exists to answer. The error is a chain no type at all could satisfy
// (certainly a typo), and an OVERRIDE naming a coordinate its own type
// does not declare (unambiguously a mistake — the override names one type).
func validateWorldChains(m *Metamodel, worldName string, world WorldDef) []string {
	var errs []string
	for _, ptr := range world.Select {
		if !anyTypeDeclaresFace(m, ptr) {
			errs = append(errs, fmt.Sprintf(
				"world %q: `select:` names face %q, which no entity type declares",
				worldName, ptr))
		}
	}
	for _, typeName := range slices.Sorted(maps.Keys(world.Overrides)) {
		def, ok := m.Entities[typeName]
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"world %q: `overrides:` names unknown entity type %q", worldName, typeName))
			continue
		}
		if len(def.Faces) == 0 {
			errs = append(errs, fmt.Sprintf(
				"world %q: `overrides:` names entity type %q, which declares no faces — "+
					"a type without content states contributes its only state to every world, "+
					"so there is nothing to override",
				worldName, typeName))
			continue
		}
		if len(world.Overrides[typeName]) == 0 {
			errs = append(errs, fmt.Sprintf(
				"world %q: `overrides:` gives entity type %q an empty chain — that resolves every "+
					"%s through `otherwise:` alone. Name the state(s), or drop the override to let "+
					"the world's `select:` apply",
				worldName, typeName, typeName))
			continue
		}
		for _, ptr := range world.Overrides[typeName] {
			if _, declared := def.Faces[ptr]; !declared {
				errs = append(errs, fmt.Sprintf(
					"world %q: `overrides:` selects face %q for entity type %q, which declares "+
						"only: %s",
					worldName, ptr, typeName, strings.Join(slices.Sorted(maps.Keys(def.Faces)), ", ")))
			}
		}
	}
	return errs
}

// validateWorldEdits checks the `edits:` target names a declared face.
//
// Step 2 does not USE this field — the copy kernel is Step 4 — but it is
// validated now so a typo surfaces against the schema that introduced it
// rather than a release later.
func validateWorldEdits(m *Metamodel, worldName string, world WorldDef) []string {
	if world.Edits == "" {
		return nil
	}
	if anyTypeDeclaresFace(m, world.Edits) {
		return nil
	}
	return []string{fmt.Sprintf(
		"world %q: `edits:` names face %q, which no entity type declares",
		worldName, world.Edits)}
}

// validateWorldCreate checks the `create:` target names a declared face.
//
// Same shape as validateWorldEdits: only the NAME is checked. Whether a given
// type declares that face is deliberately not a load-time question — a world
// spans every type, and a type that does not declare the face simply cannot be
// created from this world, which the create path reports per request.
func validateWorldCreate(m *Metamodel, worldName string, world WorldDef) []string {
	if world.Create == "" {
		return nil
	}
	if anyTypeDeclaresFace(m, world.Create) {
		return nil
	}
	return []string{fmt.Sprintf(
		"world %q: `create:` names face %q, which no entity type declares",
		worldName, world.Create)}
}

// anyTypeDeclaresFace reports whether any entity type declares ptr.
func anyTypeDeclaresFace(m *Metamodel, ptr string) bool {
	for _, def := range m.Entities {
		if _, ok := def.Faces[ptr]; ok {
			return true
		}
	}
	return false
}

// validatePropertyDefs validates property definitions for entities or relations.
// schemaName is used in error messages (e.g., "entity \"foo\"" or "relation \"bar\"").
// reserved is an optional set of reserved property names (nil for entities).
func validatePropertyDefs(
	schemaName string, props map[string]PropertyDef, m *Metamodel, reserved map[string]bool, allowComputed bool,
) []string {
	errs := make([]string, 0, len(props))
	for propName, propDef := range props {
		errs = append(errs, validatePropertyDef(schemaName, propName, propDef, m, reserved, allowComputed)...)
	}
	return errs
}

func validatePropertyDef(
	schemaName, propName string, propDef PropertyDef, m *Metamodel, reserved map[string]bool, allowComputed bool,
) []string {
	if reserved != nil && reserved[propName] {
		return []string{fmt.Sprintf("%s: property %q is reserved and cannot be used", schemaName, propName)}
	}
	// Property names reach backend DDL, so validate the safe character set at load.
	if err := ValidateSchemaName(propName); err != nil {
		return []string{fmt.Sprintf("%s: property %v", schemaName, err)}
	}
	if propDef.Type == "" {
		return []string{fmt.Sprintf("%s: property %q has no type specified", schemaName, propName)}
	}

	var errs []string
	if !isKnownPropertyType(propDef.Type, m) {
		if propDef.Type == "number" || propDef.Type == "float" {
			errs = append(errs, fmt.Sprintf(
				"%s: property %q has type %q which is not supported; use \"integer\" or \"decimal\" instead",
				schemaName, propName, propDef.Type))
		} else {
			errs = append(errs, fmt.Sprintf(
				"%s: property %q has unknown type %q (not a built-in type and not defined in 'types')",
				schemaName, propName, propDef.Type))
		}
	}
	if propDef.Type == PropertyTypeEnum && len(propDef.Values) == 0 {
		errs = append(errs, fmt.Sprintf(
			"%s: property %q is type \"enum\" but has no 'values' list", schemaName, propName))
	}
	if propDef.Unique && !isStringValuedType(propDef.Type) && propDef.Type != PropertyTypeExternalRef {
		errs = append(errs, fmt.Sprintf(
			"%s: property %q has 'unique: true' on non-string type %q; "+
				"unique is only supported on string-valued properties",
			schemaName, propName, propDef.Type))
	}
	errs = append(errs, validateComputedProperty(schemaName, propName, propDef, allowComputed)...)
	errs = append(errs, validateRollupShape(schemaName, propName, propDef, allowComputed)...)
	errs = append(errs, validateSequenceOptions(schemaName, propName, propDef, allowComputed)...)
	errs = append(errs, validateFilePropertyOptions(schemaName, propName, propDef)...)
	errs = append(errs, validateRangeOptions(schemaName, propName, propDef)...)
	errs = append(errs, validateScaleOption(schemaName, propName, propDef)...)
	errs = append(errs, validateExternalRefOptions(schemaName, propName, propDef, allowComputed)...)
	errs = append(errs, validatePropertyDisplay(schemaName, propName, propDef)...)
	errs = append(errs, validateRowsOptions(schemaName, propName, propDef, m, allowComputed)...)
	return errs
}

// validatePropertyDisplay checks the `display:` format of a property
// (TKT-SVLQQ6). Exactly one format applies. Currency needs a single-valued
// integer or decimal property, and a code shaped like ISO 4217. It checks the
// shape, not a list of codes: the browser formats every well-formed code (an
// unknown one shows as the code itself), so a list would only reject codes
// it does not know yet. Link needs a single-valued string property without
// a value set (TKT-0101IO4); link_text only applies to a link (TKT-IO9PTLD).
func validatePropertyDisplay(schemaName, propName string, propDef PropertyDef) []string {
	d := propDef.Display
	if d == nil {
		return nil
	}
	at := fmt.Sprintf("%s: property %q: display", schemaName, propName)
	formats := 0
	for _, set := range []bool{d.Currency != "", d.Link, d.Image} {
		if set {
			formats++
		}
	}
	switch {
	case d.LinkText != "" && !d.Link:
		return []string{at + ": link_text needs link: true"}
	case d.LinkText != "" && strings.TrimSpace(d.LinkText) == "":
		return []string{at + ": link_text is blank; leave it out to show the URL"}
	case formats == 0:
		return []string{at + " names no format; use currency, link or image"}
	case formats > 1:
		return []string{at + " names two formats; use one of currency, link or image"}
	case d.Link:
		return validateLinkDisplay(at, propDef)
	case d.Image:
		return validateImageDisplay(at, propDef)
	}
	var errs []string
	if !isCurrencyCode(d.Currency) {
		errs = append(errs, fmt.Sprintf(
			"%s: currency %q is not an ISO 4217 code (three upper-case letters, such as EUR)", at, d.Currency))
	}
	if !IsNumericType(propDef.Type) {
		errs = append(errs, fmt.Sprintf("%s: currency needs an integer or decimal property, not %q", at, propDef.Type))
	} else if propDef.List {
		errs = append(errs, at+": currency is not supported on a list property")
	}
	return errs
}

// validateImageDisplay checks `display: {image: true}`. It needs a `file`
// property that holds one file; an `accept` list may only narrow the image
// types, so it can never admit SVG or a non-image.
func validateImageDisplay(at string, propDef PropertyDef) []string {
	var errs []string
	switch {
	case propDef.Type != PropertyTypeFile:
		return []string{fmt.Sprintf("%s: image needs a file property, not %q", at, propDef.Type)}
	case propDef.List || propDef.FileMax() > 1:
		errs = append(errs, at+": image needs a single file; leave out list and max above 1")
	}
	for _, a := range propDef.Accept {
		if !slices.Contains(ImageMIMETypes, strings.ToLower(strings.TrimSpace(a))) {
			errs = append(errs, fmt.Sprintf("%s: accept %q is not an image type (allowed: %s; SVG is refused)",
				at, a, strings.Join(ImageMIMETypes, ", ")))
		}
	}
	return errs
}

// validateLinkDisplay checks `display: {link: true}`. A list or a value set
// renders as tags or a select, so a link format there would never apply.
func validateLinkDisplay(at string, propDef PropertyDef) []string {
	switch {
	case propDef.Type != PropertyTypeString:
		return []string{fmt.Sprintf("%s: link needs a string property, not %q", at, propDef.Type)}
	case propDef.List:
		return []string{at + ": link is not supported on a list property"}
	case len(propDef.Values) > 0:
		return []string{at + ": link is not supported on a property with values"}
	}
	return nil
}

func isCurrencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := range len(s) {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

func validateComputedProperty(schemaName, propName string, propDef PropertyDef, allowComputed bool) []string {
	if propDef.Computed == "" {
		return nil
	}
	var errs []string
	if !allowComputed {
		errs = append(errs, fmt.Sprintf("%s: property %q: computed is only supported on entity properties", schemaName, propName))
	}
	if propDef.List {
		errs = append(errs, fmt.Sprintf("%s: property %q: computed list properties are not supported", schemaName, propName))
	}
	if propDef.Type == PropertyTypeFile {
		errs = append(errs, fmt.Sprintf("%s: property %q: computed file properties are not supported", schemaName, propName))
	}
	if propDef.Default != "" {
		errs = append(errs, fmt.Sprintf("%s: property %q: computed and default are mutually exclusive", schemaName, propName))
	}
	return errs
}

// isStringValuedType reports whether a property of this type stores its value
// as a string (so the application uniqueness check, which reads values as
// strings, can see it). The built-in string-ish types qualify; integer,
// decimal, boolean, and file do not. A decimal is stored as a string, but
// "12.5" and "12.50" are one number, so a byte-wise uniqueness check would
// miss the collision. Any non-built-in type name is a custom type
// (enum/regex, defined in `types:`), whose values are strings, so it qualifies.
func isStringValuedType(typeName string) bool {
	switch typeName {
	case PropertyTypeString, PropertyTypeDate, PropertyTypeDatetime, PropertyTypeEnum, PropertyTypeRrule:
		return true
	case PropertyTypeInteger, PropertyTypeDecimal, PropertyTypeBoolean, PropertyTypeFile, PropertyTypeExternalRef:
		return false
	default:
		// A custom type (declared in `types:`) — enum or regex-validated string.
		return true
	}
}

// ValidateFileOptions checks the attachment options of a `file` property
// declared outside schema.yaml, such as a channel message property: `max`,
// `accept`, `scan`, `scan_cmd` and `transform`, by the rules of an entity
// file property. where names the property's place for the messages.
func ValidateFileOptions(where, propName string, propDef PropertyDef) []string {
	return validateFilePropertyOptions(where, propName, propDef)
}

// validateFilePropertyOptions checks the attachment-only property options
// (`max` as a count, `accept`, `scan`, `scan_cmd`, `transform`). A negative
// `max` is refused; 0 and unset both mean one file ([PropertyDef.FileMax]).
// None of these may appear on a non-`file` property. `max` on an integer is a
// value bound instead; validateRangeOptions checks it.
func validateFilePropertyOptions(schemaName, propName string, propDef PropertyDef) []string {
	var errs []string
	if propDef.Type == PropertyTypeFile {
		if propDef.Max != nil && *propDef.Max < 0 {
			errs = append(errs, fmt.Sprintf(
				"%s: property %q has max %d; must be >= 1", schemaName, propName, *propDef.Max))
		}
		errs = append(errs, validateTransformSteps(schemaName, propName, propDef.Transform)...)
		return errs
	}
	// Below here the property is NOT a file: none of the attachment options apply.
	if len(propDef.Accept) > 0 {
		errs = append(errs, fileOnlyOptionErr(schemaName, propName, "accept", propDef.Type))
	}
	if propDef.Scan != ScanDefault {
		errs = append(errs, fileOnlyOptionErr(schemaName, propName, "scan", propDef.Type))
	}
	if len(propDef.ScanCmd) > 0 || len(propDef.Transform) > 0 {
		errs = append(errs, fileOnlyOptionErr(schemaName, propName, "scan_cmd/transform", propDef.Type))
	}
	return errs
}

// validateRangeOptions checks `min` and `max` as value bounds (TKT-BRAM1A).
// They apply to a single-valued integer or decimal property only, and min
// may not exceed max. `max` on a file is the attachment cap and is checked by
// validateFilePropertyOptions.
func validateRangeOptions(schemaName, propName string, propDef PropertyDef) []string {
	if propDef.Min == nil && propDef.Max == nil {
		return nil
	}
	if propDef.Type == PropertyTypeFile {
		if propDef.Min != nil {
			return []string{fmt.Sprintf("%s: property %q sets \"min\" but is type \"file\"; "+
				"min applies to type \"integer\" only", schemaName, propName)}
		}
		return nil
	}
	if !IsNumericType(propDef.Type) {
		return []string{fmt.Sprintf("%s: property %q sets min or max but is type %q; "+
			"min and max apply to types \"integer\" and \"decimal\" (and max to \"file\")",
			schemaName, propName, propDef.Type)}
	}
	if propDef.List {
		return []string{fmt.Sprintf("%s: property %q: min and max are not supported on a list property",
			schemaName, propName)}
	}
	if propDef.Min != nil && propDef.Max != nil && *propDef.Min > *propDef.Max {
		return []string{fmt.Sprintf("%s: property %q has min %d above max %d",
			schemaName, propName, *propDef.Min, *propDef.Max)}
	}
	return nil
}

// validateScaleOption checks `scale` (TKT-DTUAG3U): only on a decimal, and
// from 0 to MaxDecimalScale.
func validateScaleOption(schemaName, propName string, propDef PropertyDef) []string {
	if propDef.Scale == nil {
		return nil
	}
	if propDef.Type != PropertyTypeDecimal {
		return []string{fmt.Sprintf("%s: property %q sets scale but is type %q; scale applies to type \"decimal\" only",
			schemaName, propName, propDef.Type)}
	}
	if *propDef.Scale < 0 || *propDef.Scale > MaxDecimalScale {
		return []string{fmt.Sprintf("%s: property %q has scale %d; must be from 0 to %d",
			schemaName, propName, *propDef.Scale, MaxDecimalScale)}
	}
	return nil
}

// validImageReencodeTargets is the allowlist of native re-encode output
// formats. Both are always within the default-safe MIME allowlist, so a native
// image step's output cannot escape the allowlist (RR-4G5YBU).
var validImageReencodeTargets = map[string]bool{"jpeg": true, "png": true}

// validateTransformSteps checks each transform step is well-formed: exactly one
// of cmd/image is set, and a native image step names a known re-encode target.
func validateTransformSteps(schemaName, propName string, steps []TransformStep) []string {
	var errs []string
	for i, step := range steps {
		switch step.Kind() {
		case "cmd":
			// Existing external-command step; validated at runtime, not here.
		case "image":
			if r := step.Image.Reencode; r != "" && !validImageReencodeTargets[r] {
				errs = append(errs, fmt.Sprintf(
					"%s: property %q transform step %d has unknown image reencode %q; want \"jpeg\" or \"png\"",
					schemaName, propName, i, r))
			}
			if q := step.Image.Quality; q != 0 && (q < 1 || q > 100) {
				errs = append(errs, fmt.Sprintf(
					"%s: property %q transform step %d has image quality %d; must be 1..100 (0 = default)",
					schemaName, propName, i, q))
			}
		default:
			errs = append(errs, fmt.Sprintf(
				"%s: property %q transform step %d must set exactly one of \"cmd\" or \"image\"",
				schemaName, propName, i))
		}
	}
	return errs
}

func fileOnlyOptionErr(schemaName, propName, option, gotType string) string {
	return fmt.Sprintf("%s: property %q sets %q but is type %q; only applies to type \"file\"",
		schemaName, propName, option, gotType)
}

// isKnownPropertyType checks if a property type is valid (built-in, legacy, or custom).
func isKnownPropertyType(typeName string, m *Metamodel) bool {
	if IsBuiltinType(typeName) {
		return true
	}
	// Legacy built-in types
	if typeName == "status" || typeName == "priority" {
		return true
	}
	// Custom types
	_, ok := m.Types[typeName]
	return ok
}

// checkUnknownKeys detects unknown top-level keys in the metamodel YAML.
// This catches common typos like "entity" instead of "entities".
func checkUnknownKeys(data []byte) error {
	var raw map[string]any
	// coverage-ignore-start: defensive: checkUnknownKeys runs only after data already unmarshaled into the Metamodel
	// struct; a map[string]any
	// parse of the same bytes cannot fail
	if unmarshalErr := yaml.Unmarshal(data, &raw); unmarshalErr != nil {
		// If we can't unmarshal as a map, the struct unmarshal already failed
		// with a better error, so skip this check
		return nil //nolint:nilerr // intentional: struct unmarshal error is better
	}
	// coverage-ignore-end

	var unknownKeyErrors []string
	for key := range raw {
		if validTopLevelKeys[key] {
			continue
		}
		if suggestion, ok := knownTypos[key]; ok {
			unknownKeyErrors = append(unknownKeyErrors,
				fmt.Sprintf("unknown key %q (did you mean %q?)", key, suggestion))
		} else {
			keys := make([]string, 0, len(validTopLevelKeys))
			for k := range validTopLevelKeys {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			unknownKeyErrors = append(unknownKeyErrors,
				fmt.Sprintf("unknown key %q (valid keys: %s)", key, strings.Join(keys, ", ")))
		}
	}

	if len(unknownKeyErrors) > 0 {
		slices.Sort(unknownKeyErrors)
		return &SchemaValidationError{Errors: unknownKeyErrors}
	}
	return nil
}

// checkUnknownValidationRuleKeys detects unknown keys inside each entry of
// the `validations:` list, so a mis-nested or misspelled block fails loudly
// at load instead of being silently dropped by yaml.Unmarshal. Rule entries
// that don't parse as a mapping are skipped (the struct unmarshal already
// produced a better error).
func checkUnknownValidationRuleKeys(data []byte) error {
	var raw struct {
		Validations []map[string]any `yaml:"validations"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil //nolint:nilerr // struct unmarshal error is better
	}

	valid := make([]string, 0, len(validValidationRuleKeys))
	for k := range validValidationRuleKeys {
		valid = append(valid, k)
	}
	slices.Sort(valid)

	var errs []string
	for i, rule := range raw.Validations {
		name, _ := rule["name"].(string)
		label := fmt.Sprintf("validations[%d]", i)
		if name != "" {
			label = fmt.Sprintf("validation %q", name)
		}
		for key := range rule {
			if validValidationRuleKeys[key] {
				continue
			}
			errs = append(errs, fmt.Sprintf(
				"%s: unknown key %q (valid keys: %s)", label, key, strings.Join(valid, ", ")))
		}
	}

	if len(errs) > 0 {
		slices.Sort(errs)
		return &SchemaValidationError{Errors: errs}
	}
	return nil
}

// DefaultMetamodel returns a minimal default metamodel
func DefaultMetamodel() *Metamodel {
	return &Metamodel{
		Version: "1.0",
		IRI:     "https://example.org/ontology/architecture#",
		Types: map[string]CustomType{
			"status": {
				Values:  []string{"draft", "proposed", "accepted", "deprecated", "rejected", "retired"},
				Default: "draft",
			},
			"priority": {
				Values: []string{"critical", "high", "medium", "low"},
			},
		},
		Entities: map[string]EntityDef{
			"requirement": {
				Label:    "Requirement",
				Aliases:  []string{"req"},
				IDPrefix: "REQ-",
				Properties: map[string]PropertyDef{
					"title":       {Type: "string", Required: true},
					"description": {Type: "string"},
					"status":      {Type: "status", Required: true},
					"priority":    {Type: "priority"},
				},
			},
			"decision": {
				Label:      "Decision",
				Aliases:    []string{"dec", "adr"},
				IDPrefixes: []string{"DEC-", "ADR-"},
				Properties: map[string]PropertyDef{
					"title":     {Type: "string", Required: true},
					"rationale": {Type: "string"},
					"status":    {Type: "status", Required: true},
				},
			},
			"solution": {
				Label:    "Solution",
				Aliases:  []string{"sol"},
				IDPrefix: "SOL-",
				Properties: map[string]PropertyDef{
					"title":       {Type: "string", Required: true},
					"description": {Type: "string"},
					"status":      {Type: "status"},
				},
			},
			"component": {
				Label:      "Component",
				Aliases:    []string{"comp"},
				IDPrefixes: []string{"COMP-", "AC-", "TC-"},
				Properties: map[string]PropertyDef{
					"title": {Type: "string", Required: true},
				},
			},
		},
		Relations: map[string]RelationDef{
			"addresses": {
				Label:       "addresses",
				Description: "A decision addresses a requirement",
				From:        []string{"decision"},
				To:          []string{"requirement"},
				Inverse:     &InverseDef{ID: "addressedBy"},
			},
			"implements": {
				Label:       "implements",
				Description: "A solution implements a decision",
				From:        []string{"solution"},
				To:          []string{"decision"},
				Inverse:     &InverseDef{ID: "implementedBy"},
			},
			"realizes": {
				Label:       "realizes",
				Description: "A component realizes a solution",
				From:        []string{"component"},
				To:          []string{"solution"},
				Inverse:     &InverseDef{ID: "realizedBy"},
			},
			"dependsOn": {
				Label:   "depends on",
				From:    []string{"component", "solution", "decision"},
				To:      []string{"component", "solution", "decision"},
				Inverse: &InverseDef{ID: "dependencyOf"},
			},
		},
		aliasMap: make(map[string]string),
	}
}

// DefaultMetamodelYAML returns the default metamodel as YAML
func DefaultMetamodelYAML() string {
	return `# Architecture Metamodel
# This file defines the entity types, relations, and validation rules for your project.

version: "1.0"
iri: "https://example.org/ontology/architecture#"

# Custom enum types (reusable across entities)
types:
  status:
    values: [draft, proposed, accepted, deprecated, rejected, retired]
    default: draft

  priority:
    values: [critical, high, medium, low]

# Entity type definitions
entities:
  requirement:
    label: Requirement
    aliases: [req]
    id_prefix: "REQ-"
    id_type: short
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      status:
        type: status
        required: true
      priority:
        type: priority

  decision:
    label: Decision
    aliases: [dec, adr]
    id_prefixes: ["DEC-", "ADR-"]
    id_type: short
    properties:
      title:
        type: string
        required: true
      rationale:
        type: string
      status:
        type: status
        required: true

  solution:
    label: Solution
    aliases: [sol]
    id_prefix: "SOL-"
    id_type: short
    properties:
      title:
        type: string
        required: true
      description:
        type: string
      status:
        type: status

  component:
    label: Component
    aliases: [comp]
    id_prefixes: ["COMP-", "AC-", "TC-"]
    id_type: short
    properties:
      title:
        type: string
        required: true

# Relation definitions
relations:
  addresses:
    label: addresses
    description: A decision addresses a requirement
    from: [decision]
    to: [requirement]
    inverse: addressedBy

  implements:
    label: implements
    description: A solution implements a decision
    from: [solution]
    to: [decision]
    inverse: implementedBy

  realizes:
    label: realizes
    description: A component realizes a solution
    from: [component]
    to: [solution]
    inverse: realizedBy

  dependsOn:
    label: depends on
    from: [component, solution, decision]
    to: [component, solution, decision]
    inverse: dependencyOf

# Custom validation rules (optional)
# Define rules to check entity properties using filter expressions.
# Uses the same syntax as --where filters: =, !=, <, <=, >, >=, =~ (regex)
#
# validations:
#   - name: accepted-requirements-need-priority
#     description: "Accepted requirements must have a priority assigned"
#     entity_type: requirement
#     when:                        # IF these conditions match...
#       - "status=accepted"
#     then:                        # THEN these must be true
#       - "priority!="
#     severity: error
#
#   - name: decisions-need-rationale
#     description: "All decisions should have a rationale"
#     entity_type: decision
#     then:
#       - "rationale!="
#     severity: warning
`
}

// validateValidationRelations checks every `relations:` constraint on a
// validation rule: the relation type must be declared, and the bounds must
// be satisfiable.
//
// Same rationale as validateValidationFaces, and the same failure mode this
// ticket exists to eliminate. A misspelled relation type counts zero
// relations forever. Under `min:` that is merely loud (the gate fires on
// everything); under `max:` it is silent — the gate reports "satisfied"
// precisely because it is looking at a relation type nothing uses. The
// outer key allowlist catches `relationz:`; this catches the same typo one
// level down, where the consequence is worse.
func validateValidationRelations(m *Metamodel) []string {
	var errs []string
	for _, rule := range m.Validations {
		for _, relType := range slices.Sorted(maps.Keys(rule.Relations)) {
			c := rule.Relations[relType]
			relDef, relOK := m.GetRelationDef(relType)
			if !relOK {
				errs = append(errs, fmt.Sprintf(
					"validation %q: relations: relation type %q is not declared — "+
						"the constraint would count nothing and pass forever",
					rule.Name, relType))
			}
			errs = append(errs, validateConstraintDirection(rule.Name, relType, c, relDef, relOK)...)
			errs = append(errs, validateConstraintTargetType(m, rule.Name, relType, c, relDef, relOK)...)
			if c.Min == nil && c.Max == nil {
				errs = append(errs, fmt.Sprintf(
					"validation %q: relations %q: needs `min:` or `max:` — "+
						"a constraint with neither bound checks nothing",
					rule.Name, relType))
			}
			if c.Min != nil && *c.Min < 0 {
				errs = append(errs, fmt.Sprintf(
					"validation %q: relations %q: `min: %d` is negative",
					rule.Name, relType, *c.Min))
			}
			if c.Max != nil && *c.Max < 0 {
				errs = append(errs, fmt.Sprintf(
					"validation %q: relations %q: `max: %d` is negative",
					rule.Name, relType, *c.Max))
			}
			if c.Min != nil && c.Max != nil && *c.Min > *c.Max {
				errs = append(errs, fmt.Sprintf(
					"validation %q: relations %q: `min: %d` exceeds `max: %d` — "+
						"no entity can satisfy this constraint",
					rule.Name, relType, *c.Min, *c.Max))
			}
		}
	}
	return errs
}

// validateConstraintDirection checks a constraint's `direction:`.
//
// Two ways it can be wrong, both silent at runtime. An unrecognized word
// would fall back to outgoing, so a rule meaning "incoming" would quietly
// count the opposite edges. And `direction:` on a symmetric relation is
// incoherent: symmetry is a presentation convention over ONE stored row, so
// a query from the other endpoint finds nothing and the two ends of the same
// relationship get different counts depending on which way round the edge was
// written.
func validateConstraintDirection(
	ruleName, relType string, c RelationConstraint, relDef *RelationDef, relOK bool,
) []string {
	if c.Direction == "" {
		return nil
	}
	var errs []string
	if c.Direction != RelationDirectionOutgoing && c.Direction != RelationDirectionIncoming {
		errs = append(errs, fmt.Sprintf(
			"validation %q: relations %q: `direction: %s` is not valid — use %q or %q",
			ruleName, relType, c.Direction, RelationDirectionOutgoing, RelationDirectionIncoming))
		return errs
	}
	if relOK && relDef.Symmetric {
		errs = append(errs, fmt.Sprintf(
			"validation %q: relations %q: `direction:` is not valid on a symmetric relation — "+
				"a symmetric edge is stored once with no preferred direction, so the two "+
				"endpoints would get different counts for the same relationship; omit the key",
			ruleName, relType))
	}
	return errs
}

// validateConstraintTargetType checks `target_type:` and, through it, the
// `where:` clauses.
//
// A `target_type` the relation cannot reach matches nothing, so the
// constraint passes forever while appearing to guard something — the same
// failure `faces:` and the relation-type check above already refuse.
//
// `where` is checked against whichever far types are possible. With
// `target_type` set that is exactly one, so an unknown property is
// unambiguous. Without it the relation may reach several types, and a
// property some of them declare is legitimate — so only a property NONE of
// them declares is an error. That case is worth catching loudly: at runtime
// an unevaluable target counts as matching whenever `max:` is set, so a
// mistyped property turns a `max: 0` gate into one that fires on everything,
// with no diagnostic saying why.
func validateConstraintTargetType(
	m *Metamodel, ruleName, relType string, c RelationConstraint, relDef *RelationDef, relOK bool,
) []string {
	if !relOK {
		return nil // the relation-type error already reported; nothing to resolve against.
	}
	var errs []string

	// The far end is the head for an outgoing constraint, the tail for an
	// incoming one.
	reachable := relDef.To
	if c.IsIncoming() {
		reachable = relDef.From
	}

	farTypes := reachable
	if c.TargetType != "" {
		canonical := m.ResolveAlias(c.TargetType)
		if _, ok := m.GetEntityDef(canonical); !ok {
			errs = append(errs, fmt.Sprintf(
				"validation %q: relations %q: `target_type: %s` is not a declared entity type",
				ruleName, relType, c.TargetType))
			return errs
		}
		// Both sides canonicalized: `to:`/`from:` may name an alias, and
		// comparing a resolved name against a raw list would reject EVERY
		// spelling of a legitimate target_type. The runtime resolves both
		// sides too (sameEntityType), so this keeps load and check agreeing
		// by construction rather than by the happy accident that
		// validateRelationReferences currently rejects an aliased `to:`.
		reaches := slices.ContainsFunc(reachable, func(t string) bool {
			return m.ResolveAlias(t) == canonical
		})
		if !reaches {
			errs = append(errs, fmt.Sprintf(
				"validation %q: relations %q: `target_type: %s` is not reachable — "+
					"%s %q connects to %v; the constraint would count nothing and pass forever",
				ruleName, relType, c.TargetType, farEndWord(c), relType, reachable))
			return errs
		}
		farTypes = []string{canonical}
	}

	errs = append(errs, validateConstraintWhere(m, ruleName, relType, c, farTypes)...)
	return errs
}

// validateConstraintWhere reports `where` properties that NO possible far type
// declares. See validateConstraintTargetType for why only the none-of-them
// case is an error.
func validateConstraintWhere(
	m *Metamodel, ruleName, relType string, c RelationConstraint, farTypes []string,
) []string {
	if len(c.Where) == 0 || len(farTypes) == 0 {
		return nil
	}
	var errs []string
	for _, clause := range c.Where {
		prop := wherePropertyName(clause)
		if prop == "" {
			continue // malformed; the engine's own parse reports it.
		}
		anyDeclares := false
		for _, typeName := range farTypes {
			def, ok := m.GetEntityDef(typeName)
			if !ok {
				continue
			}
			if _, has := def.Properties[prop]; has {
				anyDeclares = true
				break
			}
		}
		if !anyDeclares {
			errs = append(errs, fmt.Sprintf(
				"validation %q: relations %q: `where: %s` names property %q, which none of "+
					"%v declares — the filter can never be evaluated",
				ruleName, relType, clause, prop, farTypes))
		}
	}
	return errs
}

// whereOperators are the filter operators [wherePropertyName] splits on,
// longest-first so "!=" and ">=" are not misread as their single-character
// prefixes.
//
// This duplicates the operator set in internal/filter because metamodel may
// not import it (arch-lint). Drift is guarded from the other side: a test in
// internal/filter fails if that package's operators and this list diverge.
var whereOperators = []string{"<=", ">=", "!=", "=~", "~", "<", ">", "="}

// WhereOperators returns the operator set [wherePropertyName] recognizes.
// Exported for the drift guard in internal/filter; not part of the metamodel
// API surface.
func WhereOperators() []string { return slices.Clone(whereOperators) }

// wherePropertyName extracts the property a filter clause names, or "" if the
// clause has no recognizable operator.
//
// Deliberately a local scan rather than a call into internal/filter: metamodel
// may not depend on that package, and this needs only the name to the left of
// the operator.
//
// An unrecognized clause yields "", which SKIPS the check rather than
// reporting an error — so a parser that falls behind internal/filter loses a
// load-time diagnostic but never rejects a schema that is actually valid.
func wherePropertyName(clause string) string {
	for _, op := range whereOperators {
		if i := strings.Index(clause, op); i > 0 {
			return strings.TrimSpace(clause[:i])
		}
	}
	return ""
}

// farEndWord names the side of the relation a constraint looks at, for error
// messages.
func farEndWord(c RelationConstraint) string {
	if c.IsIncoming() {
		return "incoming side of"
	}
	return "outgoing side of"
}

// validateValidationFaces checks that every face named in a rule's `faces:`
// scope is one the target type declares (TKT-4Y6CMV).
//
// A load error rather than a silent no-match, for the same reason an
// unparseable `when:` is: a rule scoped to a face that does not exist matches
// nothing, so it passes forever while appearing to guard something. That is
// the worst failure mode a validator has — a check that reports success over
// data it never looked at.
//
// A rule with no `entity_type:` applies to every type, and types legitimately
// declare different faces, so the scope is satisfied if ANY type declares the
// name. Only a name no type declares is rejected.
func validateValidationFaces(m *Metamodel) []string {
	var errs []string
	for _, rule := range m.Validations {
		if len(rule.Faces) == 0 {
			continue
		}
		for _, face := range rule.Faces {
			if targets := rule.TargetTypes(); targets != nil {
				for _, target := range targets {
					errs = append(errs, validateRuleFaceOnType(m, rule.Name, face, target)...)
				}
				continue
			}
			if !anyTypeDeclaresFace(m, face) {
				errs = append(errs, fmt.Sprintf(
					"validation %q: `faces: [%s]` names a face no entity type declares — "+
						"the rule would match nothing and pass forever", rule.Name, face))
			}
		}
	}
	return errs
}

// validateValidationPer checks the `per:` key of every validation rule
// (BUG-8KDJRFP). `per: entity` picks the row to judge by the default world,
// so it cannot also take a `faces:` scope, which picks rows by name, nor
// `enforce: write`, whose write path judges the row being written.
func validateValidationPer(m *Metamodel) []string {
	var errs []string
	for _, rule := range m.Validations {
		switch rule.Per {
		case "", PerFace:
			continue
		case PerEntity:
		default:
			errs = append(errs, fmt.Sprintf(
				"validation %q: `per: %s` is not supported (valid: %s, %s)",
				rule.Name, rule.Per, PerFace, PerEntity))
			continue
		}
		if len(rule.Faces) > 0 {
			errs = append(errs, fmt.Sprintf(
				"validation %q: `per: entity` cannot be combined with `faces:`: "+
					"per: entity judges the face the default world serves", rule.Name))
		}
		if rule.Enforce != "" {
			errs = append(errs, fmt.Sprintf(
				"validation %q: `per: entity` cannot be combined with `enforce:`: "+
					"a write-enforced rule judges the row being written", rule.Name))
		}
	}
	return errs
}

// validateValidationEnforce checks the `enforce:` key of every validation rule
// (TKT-5CESLHD).
//
// A write-enforced rule runs on every write of its types, inside the write.
// It reads the entity being written through the predicate engine, and its
// relations only through a one-hop `related(...)`. The load refuses the parts
// of a rule that would need more: Lua, which must never run on the write
// path, and `relations:` or `content:`, which the write-path evaluator does
// not answer. Refusing them is the safe direction: dropping them silently
// would leave a rule that looks enforced but checks less than it says. The
// shapes of `related(...)` are checked where the conditions compile, in
// internal/writerule.
func validateValidationEnforce(m *Metamodel) []string {
	var errs []string
	for _, rule := range m.Validations {
		switch rule.Enforce {
		case "":
			continue
		case EnforceWrite:
		default:
			errs = append(errs, fmt.Sprintf(
				"validation %q: `enforce: %s` is not supported (valid: %s)",
				rule.Name, rule.Enforce, EnforceWrite))
			continue
		}
		refuse := func(key, why string) {
			errs = append(errs, fmt.Sprintf(
				"validation %q: `enforce: write` cannot be combined with `%s:` (%s)",
				rule.Name, key, why))
		}
		if rule.Lua != "" {
			refuse("lua", "Lua never runs on the write path")
		}
		if rule.LuaFile != "" {
			refuse("lua_file", "Lua never runs on the write path")
		}
		if len(rule.LuaArgs) > 0 {
			refuse("lua_args", "Lua never runs on the write path")
		}
		if len(rule.Relations) > 0 {
			refuse("relations", "a write-enforced rule reads only the entity being written")
		}
		if rule.Content != nil {
			refuse("content", "a write-enforced rule checks properties only")
		}
		if rule.Severity != "" && rule.Severity != "error" {
			errs = append(errs, fmt.Sprintf(
				"validation %q: `enforce: write` needs `severity: error` or no severity, not %q",
				rule.Name, rule.Severity))
		}
		if len(rule.Then) == 0 && rule.ThenCondition == "" {
			errs = append(errs, fmt.Sprintf(
				"validation %q: `enforce: write` needs `then:` or `then_condition:` — "+
					"the rule would check nothing", rule.Name))
		}
	}
	return errs
}

// validateRuleFaceOnType checks one `faces:` entry of a rule against one of
// the types the rule targets.
func validateRuleFaceOnType(m *Metamodel, ruleName, face, typ string) []string {
	def, ok := m.Entities[typ]
	if !ok {
		return nil // the unknown-type error is reported elsewhere
	}
	if _, declared := def.Faces[face]; declared {
		return nil
	}
	// A type with NO faces gets its own message. The general one would end
	// in "(declares: )", which reads like a bug in the error rather than the
	// actual situation: the key does not apply to this type at all.
	if len(def.Faces) == 0 {
		return []string{fmt.Sprintf(
			"validation %q: `faces: [%s]` but entity %q declares no `faces:` — "+
				"a type with one content state needs no scope; drop the key, "+
				"or declare the states on the type",
			ruleName, face, typ)}
	}
	return []string{fmt.Sprintf(
		"validation %q: `faces: [%s]` names no declared face of entity %q "+
			"(declares: %s) — the rule would match nothing and pass forever",
		ruleName, face, typ, strings.Join(slices.Sorted(maps.Keys(def.Faces)), ", "))}
}

// queryScopeName is the grammar for a `query_scopes:` key: an ASCII
// identifier, optionally dash- or underscore-separated.
//
// An ALLOWLIST here, where [ValidateSchemaName] is a blocklist, and the
// difference is deliberate. That function must stay lenient because shipped
// metamodels already use dashes and internal spaces in entity and property
// names, so an allowlist would reject valid existing schemas. `query_scopes:`
// is new, so no config can break — and the name is a REFERENCE token: it
// appears as `query_scope:` in app.yaml and is the obvious candidate
// for a `?query_scope=` parameter when the SPA grows a scope switcher.
//
// RR-3JRSFV deferred exactly this tightening for world names, on the grounds
// that "the correct charset is a function of the surface that will carry it,
// which is not yet designed". For scopes that surface is designed and lands
// with this feature, so the tightening is free now and breaking later.
var queryScopeName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*([_-][A-Za-z0-9]+)*$`)

// validateQueryScopes checks the `query_scopes:` declarations on every entity
// type. Like [validateWorlds] these are LOAD-TIME refusals: a scope decides
// whether a row is in a collection, so one that silently failed to load would
// show rows an operator believed were hidden.
//
// Only the NAME and the shape are checked here. Whether the expression
// compiles is internal/scopes' job, for the reason its package doc gives:
// compiling needs internal/predicatefns, which imports this package.
func validateQueryScopes(m *Metamodel) []string {
	var errs []string
	for _, typeName := range slices.Sorted(maps.Keys(m.Entities)) {
		def := m.Entities[typeName]
		for _, scopeName := range slices.Sorted(maps.Keys(def.QueryScopes)) {
			errs = append(errs, validateQueryScopeName(typeName, scopeName)...)
			if strings.TrimSpace(def.QueryScopes[scopeName]) == "" {
				errs = append(errs, fmt.Sprintf(
					"entity %q: query scope %q has an empty expression — "+
						"a scope that selects nothing is a typo, not a filter",
					typeName, scopeName))
			}
		}
	}
	return errs
}

// validateQueryScopeName rejects a reserved or malformed scope name.
func validateQueryScopeName(typeName, scopeName string) []string {
	if strings.EqualFold(scopeName, AllQueryScopeName) {
		// Case-folded for the reason validateWorlds gives: YAML keys are
		// case-sensitive but humans are not, and an `All:` scope that
		// shadowed the implicit withdrawal would leave no way to ask for
		// the unfiltered set.
		return []string{fmt.Sprintf(
			"entity %q: query scope %q is reserved — %q is implicit and always means "+
				"\"no predicate\", so a view can use it to withdraw the default scope",
			typeName, scopeName, AllQueryScopeName)}
	}
	if !queryScopeName.MatchString(scopeName) {
		return []string{fmt.Sprintf(
			"entity %q: query scope %q is not a valid name — use letters and digits, "+
				"separated by single dashes or underscores (e.g. %q or %q)",
			typeName, scopeName, "actief", "recent_done")}
	}
	return nil
}
