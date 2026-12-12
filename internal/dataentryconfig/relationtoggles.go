package dataentryconfig

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// RelationToggle is one entry of `relation_toggles:` (TKT-OQQ48UH): a button
// on the entity page that creates or removes one relation between the
// current user's person entity and the entity, such as Follow.
//
// The button is a shortcut, not a grant. The SPA writes through the
// relation endpoints, so the relation ACL decides as for any other write.
type RelationToggle struct {
	// Relation is named from the entity's side: a stored relation runs from
	// the entity to the user, and its inverse name from the user to the
	// entity.
	Relation string `yaml:"relation" json:"relation"`
	// Label names the button while the relation does not exist; LabelActive
	// while it does, empty meaning Label.
	Label       string `yaml:"label" json:"label"`
	LabelActive string `yaml:"label_active,omitempty" json:"label_active,omitempty"`
	// Icon is shown while the relation does not exist; IconActive while it
	// does, empty meaning Icon.
	Icon       string `yaml:"icon,omitempty" json:"icon,omitempty"`
	IconActive string `yaml:"icon_active,omitempty" json:"icon_active,omitempty"`
	// EntityTypes are the types that show the button. Required: the
	// relation names which types can stand at the entity's end.
	EntityTypes []string `yaml:"entity_types" json:"entity_types"`
}

// RelationToggleEnds is a toggle's relation as it is stored: its type, and
// whether the entity is its source.
type RelationToggleEnds struct {
	Relation       string
	EntityIsSource bool
}

// Ends resolves the toggle's relation name against meta. false means the
// name is neither a relation nor an inverse name.
func (t RelationToggle) Ends(meta *metamodel.Metamodel) (RelationToggleEnds, bool) {
	if meta == nil {
		return RelationToggleEnds{}, false
	}
	if _, ok := meta.Relations[t.Relation]; ok {
		return RelationToggleEnds{Relation: t.Relation, EntityIsSource: true}, true
	}
	for _, name := range slices.Sorted(maps.Keys(meta.Relations)) {
		if inv := meta.Relations[name].Inverse; inv != nil && inv.ID != "" && inv.ID == t.Relation {
			return RelationToggleEnds{Relation: name}, true
		}
	}
	return RelationToggleEnds{}, false
}

var relationToggleKeys = []string{"relation", "label", "label_active", "icon", "icon_active", "entity_types"}

// validateRelationToggles checks every toggle: known keys, a label, known
// icons, a relation the schema declares, and entity types that can stand at
// the entity's end of it. data is the raw YAML, needed for the unknown-key
// check.
func validateRelationToggles(data []byte, cfg *Config, meta *metamodel.Metamodel) []string {
	errs := relationTogglesUnknownKeys(data)
	for _, name := range slices.Sorted(maps.Keys(cfg.RelationToggles)) {
		tg := cfg.RelationToggles[name]
		where := "relation_toggles." + name
		if strings.TrimSpace(tg.Label) == "" {
			errs = append(errs, where+": label is required")
		}
		errs = append(errs, validateIconName(tg.Icon, where+".icon")...)
		errs = append(errs, validateIconName(tg.IconActive, where+".icon_active")...)
		if len(tg.EntityTypes) == 0 {
			errs = append(errs, where+": entity_types is required")
		}
		if meta == nil {
			continue
		}
		errs = append(errs, relationToggleSchemaErrors(where, tg, meta)...)
	}
	return errs
}

func relationToggleSchemaErrors(where string, tg RelationToggle, meta *metamodel.Metamodel) []string {
	if strings.TrimSpace(tg.Relation) == "" {
		return []string{where + ": relation is required"}
	}
	ends, ok := tg.Ends(meta)
	if !ok {
		return []string{fmt.Sprintf("%s: relation %q is neither a relation nor an inverse name in the schema",
			where, tg.Relation)}
	}
	def := meta.Relations[ends.Relation]
	allowed := def.To
	if ends.EntityIsSource {
		allowed = def.From
	}
	allowed = metamodel.ExpandTypeNames(meta, allowed)
	var errs []string
	for _, typ := range tg.EntityTypes {
		switch {
		case !meta.HasEntityType(typ):
			errs = append(errs, fmt.Sprintf("%s: unknown entity type %q", where, typ))
		case len(allowed) > 0 && !slices.Contains(allowed, typ):
			errs = append(errs, fmt.Sprintf("%s: %q cannot stand at the entity's end of %q (%s)",
				where, typ, tg.Relation, strings.Join(allowed, ", ")))
		}
	}
	return errs
}

func relationTogglesUnknownKeys(data []byte) []string {
	var raw struct {
		Toggles map[string]map[string]any `yaml:"relation_toggles"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil
	}
	var errs []string
	for _, name := range slices.Sorted(maps.Keys(raw.Toggles)) {
		errs = append(errs, unknownKeysIn("relation_toggles."+name, raw.Toggles[name], relationToggleKeys)...)
	}
	return errs
}
