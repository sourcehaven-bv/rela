package metamodel

import (
	"strings"
)

// rebuildAliasMap rebuilds the alias map from all entity definitions.
// Called after merging includes to ensure aliases from included files are registered.
func (m *Metamodel) rebuildAliasMap() {
	m.aliasMap = make(map[string]string)
	for name, def := range m.Entities {
		m.aliasMap[strings.ToLower(name)] = name
		for _, alias := range def.Aliases {
			m.aliasMap[strings.ToLower(alias)] = name
		}
	}
}

// InitAliases initializes the alias map from entity definitions.
// Call this after programmatically constructing a Metamodel (e.g., via testutil builders)
// to enable alias resolution. Not needed when using Parse() which calls this automatically.
func (m *Metamodel) InitAliases() {
	m.rebuildAliasMap()
}

// ResolveAlias returns the canonical entity type name for an alias
func (m *Metamodel) ResolveAlias(alias string) string {
	if m.aliasMap == nil {
		return alias
	}
	if canonical, ok := m.aliasMap[alias]; ok {
		return canonical
	}
	return alias
}

// GetEntityDef returns the entity definition for a type (resolving aliases)
func (m *Metamodel) GetEntityDef(entityType string) (*EntityDef, bool) {
	// First try direct lookup
	if def, ok := m.Entities[entityType]; ok {
		return &def, true
	}
	// Try alias resolution
	canonical := m.ResolveAlias(entityType)
	if def, ok := m.Entities[canonical]; ok {
		return &def, true
	}
	return nil, false
}

// DisplayTitle returns the display title for an entity using its type's primary property.
// Falls back to entity ID if no entity definition found or no primary property value is set.
func (m *Metamodel) DisplayTitle(id, entityType string, properties map[string]any) string {
	if def, ok := m.GetEntityDef(entityType); ok {
		return def.DisplayTitle(id, properties)
	}
	return id
}

// WholeDisplayTitle is [Metamodel.DisplayTitle] for a row as one reader
// sees it: it falls back to id when any property the title is made of is
// absent from properties. A gated read leaves out a property the reader may
// not see, and a plain DisplayTitle would then render part of a templated
// title ("Ada " with the surname hidden), which shows the readable half and
// that a hidden half exists (BUG-R9EHKV).
func (m *Metamodel) WholeDisplayTitle(id, entityType string, properties map[string]any) string {
	if def, ok := m.GetEntityDef(entityType); ok {
		for _, prop := range def.DisplayProperties() {
			if _, present := properties[prop]; !present {
				return id
			}
		}
	}
	return m.DisplayTitle(id, entityType, properties)
}

// GetRelationDef returns the relation definition
func (m *Metamodel) GetRelationDef(name string) (*RelationDef, bool) {
	if def, ok := m.Relations[name]; ok {
		return &def, true
	}
	return nil, false
}

// InferEntityType returns the type whose id prefix id starts with, or "" if
// none does. Prefixes compare with case folded ([EntityDef.MatchesID]).
// When several types match, a prefix in the id's exact case wins over a
// folded one, so folding never changes an answer a byte-exact match gave
// (BUG-4OPP525). Then the longer prefix wins, then the smaller type name,
// so the answer does not depend on map order.
func (m *Metamodel) InferEntityType(id string) string {
	var (
		bestName  string
		bestMatch prefixMatch
	)
	for name, def := range m.Entities {
		match, ok := def.idPrefixMatch(id)
		if !ok {
			continue
		}
		if bestName == "" || match.beats(bestMatch) || (!bestMatch.beats(match) && name < bestName) {
			bestName, bestMatch = name, match
		}
	}
	return bestName
}

// EntityTypes returns all entity type names
func (m *Metamodel) EntityTypes() []string {
	types := make([]string, 0, len(m.Entities))
	for name := range m.Entities {
		types = append(types, name)
	}
	return types
}

// RelationTypes returns all relation type names
func (m *Metamodel) RelationTypes() []string {
	types := make([]string, 0, len(m.Relations))
	for name := range m.Relations {
		types = append(types, name)
	}
	return types
}

// HasEntityType returns true if the entity type exists in the metamodel.
func (m *Metamodel) HasEntityType(entityType string) bool {
	_, ok := m.GetEntityDef(entityType)
	return ok
}

// HasEntityProperty reports whether the entity type declares the property.
func (m *Metamodel) HasEntityProperty(entityType, property string) bool {
	def, ok := m.GetEntityDef(entityType)
	if !ok {
		return false
	}
	_, ok = def.Properties[property]
	return ok
}

// HasValidationRule returns true if a validation rule with the given name exists.
func (m *Metamodel) HasValidationRule(ruleName string) bool {
	for _, rule := range m.Validations {
		if rule.Name == ruleName {
			return true
		}
	}
	return false
}

// StringShaped reports whether a scalar property's stored value is a string
// whose byte order IS its order (string, enum, date, datetime, custom type).
// It is the one definition every SQL pushdown shares — the list page
// pushdown, the derived indexes and relation-traversal validation — so what
// may be compared in SQL means the same thing everywhere.
//
// A package function rather than a method: it reads only m.Types, and
// Metamodel's exported API is capped (plimsoll).
//
// Nil: accepted for m; only the built-in string-shaped types qualify then.
func StringShaped(m *Metamodel, pd PropertyDef) bool {
	if pd.List {
		return false
	}
	switch pd.Type {
	case PropertyTypeString, PropertyTypeEnum, PropertyTypeDate, PropertyTypeDatetime:
		return true
	case PropertyTypeExternalRef:
		// An object, never pushed as a string comparison: list pushdown,
		// query scopes and derived-index inference all refuse it here
		// (TKT-SM20FG D7). Its one store predicate is PropKeyEqual.
		return false
	case PropertyTypeRows:
		return false
	case PropertyTypeDecimal:
		// Stored as text, but "9" < "10" and "12.5" == "12.50" only hold
		// numerically, so a byte comparison in SQL would be wrong. Decimal
		// filters and sorts stay on the Go path (TKT-DTUAG3U).
		return false
	}
	if m == nil {
		return false
	}
	_, custom := m.Types[pd.Type]
	return custom
}
