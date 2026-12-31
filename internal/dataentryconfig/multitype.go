package dataentryconfig

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// ListTypes holds the keys of a list whose rows have several entity types
// (TKT-R639IM3), and the world its create button opens in. It is embedded
// inline in [List], so its keys sit directly on the list in YAML and JSON.
//
// EntityTypes replaces `entity_type`. An abstract type stands for its
// variants. After load it holds two or more concrete types, or is empty: a
// set that expands to one type becomes that list's EntityType.
//
// CreateForms maps a row type to the form that creates it. A list with
// several types offers one create entry per mapped type, in place of
// `create_form`.
type ListTypes struct {
	EntityTypes []string          `yaml:"entity_types,omitempty" json:"entities,omitempty"`
	CreateForms map[string]string `yaml:"create_forms,omitempty" json:"create_forms,omitempty"`
	// CreateWorld is the world the create button opens its form in, for when a
	// new entity belongs in a DIFFERENT face than the one this list shows.
	//
	// An ISMS list rendered in `published` creates a DRAFT: nobody authors
	// straight into the published face. Without this the form would inherit the
	// list's world, write the published face, and publish by the act of
	// creating.
	//
	// It is on the list's create BUTTON rather than on the form because the
	// form is generic — the same `new_policy` form is reachable from several
	// places, and which face a new entity starts in is a property of the
	// workflow that opened it, not of the field layout. The form receives the
	// world as a runtime parameter.
	//
	// Empty: the form opens in the list's own world (the ordinary case, where a
	// list shows the same face you author into). Validated at load against the
	// declared worlds, and against whether the target world actually resolves a
	// face for this type — see validateCreateWorld.
	CreateWorld string `yaml:"create_world,omitempty" json:"create_world,omitempty"`
}

// IsMultiType reports whether the list's rows have several entity types.
func (t ListTypes) IsMultiType() bool { return len(t.EntityTypes) > 1 }

// RowTypes returns the entity types of the list's rows: its EntityTypes, or
// its one EntityType.
func (l List) RowTypes() []string {
	if l.IsMultiType() {
		return slices.Clone(l.EntityTypes)
	}
	return []string{l.EntityType}
}

// IsMultiTypeList reports whether id names a list with several row types.
func (c *Config) IsMultiTypeList(id string) bool {
	l, ok := c.Lists[id]
	return ok && l.IsMultiType()
}

// normalizeListTypes expands abstract names in each list's `entity_types`
// and reports a type named twice, or a list that sets both keys. A set that
// expands to one type becomes the list's `entity_type`, so a schema that
// drops a variant does not stop the server.
func normalizeListTypes(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string
	for _, id := range slices.Sorted(maps.Keys(cfg.Lists)) {
		l := cfg.Lists[id]
		if l.EntityTypes == nil {
			continue
		}
		if l.EntityType != "" {
			errs = append(errs, fmt.Sprintf("list %q: sets both entity_type and entity_types; use one", id))
			continue
		}
		if dup := duplicateListType(meta, l.EntityTypes); dup != "" {
			errs = append(errs, fmt.Sprintf(
				"list %q: entity_types names %q more than once (directly or through an abstract type)", id, dup))
			continue
		}
		types := l.EntityTypes
		if meta != nil {
			types = metamodel.ExpandTypeNames(meta, types)
		}
		switch len(types) {
		case 0:
			errs = append(errs, fmt.Sprintf("list %q: entity_types is empty", id))
			continue
		case 1:
			if err := collapsedCreateFormsError(id, l, types[0]); err != "" {
				errs = append(errs, err)
				continue
			}
			l.EntityType, l.EntityTypes = types[0], nil
			if form, ok := l.CreateForms[types[0]]; ok {
				l.CreateForm = form
			}
			l.CreateForms = nil
		default:
			l.EntityTypes = types
		}
		cfg.Lists[id] = l
	}
	return errs
}

// collapsedCreateFormsError reports create_forms a list of the one type t
// cannot keep: a form for another type, or a create_form beside them.
func collapsedCreateFormsError(id string, l List, t string) string {
	if len(l.CreateForms) > 0 && l.CreateForm != "" {
		return fmt.Sprintf("list %q: sets both create_form and create_forms; use one", id)
	}
	for _, other := range slices.Sorted(maps.Keys(l.CreateForms)) {
		if other != t {
			return fmt.Sprintf("list %q: create_forms names %q, which is not among its entity_types", id, other)
		}
	}
	return ""
}

func duplicateListType(meta *metamodel.Metamodel, names []string) string {
	seen := map[string]bool{}
	for _, name := range names {
		expanded := []string{name}
		if variants, ok := metamodel.VariantsOf(meta, name); ok {
			expanded = variants
		}
		for _, t := range expanded {
			if seen[t] {
				return t
			}
			seen[t] = true
		}
	}
	return ""
}

// validateMultiTypeList checks a list with several row types. Columns,
// sort, filters and filter controls may name only properties that every
// type declares alike, and the keys that assume one row type are refused.
func validateMultiTypeList(listID string, list List, cfg *Config, meta *metamodel.Metamodel) []string {
	at := fmt.Sprintf("list %q", listID)
	defs := make([]namedDef, 0, len(list.EntityTypes))
	var errs []string
	for _, t := range list.EntityTypes {
		def, ok := meta.GetEntityDef(t)
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: unknown entity type %q", at, t))
			continue
		}
		defs = append(defs, namedDef{name: t, def: def})
	}
	if len(errs) > 0 {
		return errs
	}
	errs = append(errs, refusedMultiTypeKeys(at, list)...)
	errs = append(errs, multiTypeColumnErrors(at, list, defs)...)
	errs = append(errs, multiTypeSortErrors(at, list, defs)...)
	errs = append(errs, multiTypeFilterErrors(at, list, defs)...)
	errs = append(errs, multiTypeCreateFormErrors(at, list, cfg)...)
	for _, t := range list.EntityTypes {
		errs = append(errs, checkQueryScopeRef(meta, "list", listID, t, list.QueryScope)...)
	}
	return errs
}

func refusedMultiTypeKeys(at string, list List) []string {
	set := []struct {
		key string
		on  bool
	}{
		{"create_form", list.CreateForm != ""},
		{"create_world", list.CreateWorld != ""},
		{"edit_form", list.EditForm != ""},
		{"detail_view", list.DetailView != ""},
		{"actions", len(list.Actions) > 0},
		{"toolbar_actions", len(list.ToolbarActions) > 0},
		{"export_render", list.ExportRender != ""},
		{"group_by", list.GroupBy != nil},
		{"order", list.Order != ""},
		{"suggestions", list.Suggestions != nil},
		{"assign", list.Assign != nil},
	}
	var errs []string
	for _, k := range set {
		if k.on {
			errs = append(errs, fmt.Sprintf("%s: %s is not supported on a list with several entity_types", at, k.key))
		}
	}
	return errs
}

func multiTypeColumnErrors(at string, list List, defs []namedDef) []string {
	var errs []string
	for i, c := range list.Columns {
		col := fmt.Sprintf("%s: column[%d]", at, i)
		errs = append(errs, refuseColumnRender(col, c)...)
		switch {
		case c.Busy != "", c.Relation != "", hasToggleKeys(c):
			errs = append(errs, col+": a list with several entity_types takes property and face columns only")
		case c.Face:
			for _, d := range defs {
				if len(d.def.Faces) == 0 {
					errs = append(errs, fmt.Sprintf("%s is a face column, but entity %q declares no faces", col, d.name))
				}
			}
		case c.Property != "":
			errs = append(errs, sharedPropertyProblem(col, c.Property, defs)...)
		}
	}
	return errs
}

func multiTypeSortErrors(at string, list List, defs []namedDef) []string {
	var errs []string
	for i, s := range list.Sort {
		if !validSortDirections[s.Direction] {
			errs = append(errs, fmt.Sprintf("%s: sort[%d] has invalid direction %q (valid: asc, desc)", at, i, s.Direction))
		}
		if s.Property == "" || s.Property == "id" || s.Property == "modified" {
			continue
		}
		errs = append(errs, sharedPropertyProblem(fmt.Sprintf("%s: sort[%d]", at, i), s.Property, defs)...)
	}
	return errs
}

func multiTypeFilterErrors(at string, list List, defs []namedDef) []string {
	var errs []string
	for i, f := range list.Filters {
		if !validFilterOperators[f.Operator] {
			errs = append(errs, fmt.Sprintf("%s: filter[%d] has invalid operator %q (valid: %s)",
				at, i, f.Operator, joinMapKeys(validFilterOperators)))
		}
		if f.HasProperty() && entity.IsEntityPropertyKey(f.Property) {
			errs = append(errs, sharedPropertyProblem(fmt.Sprintf("%s: filter[%d]", at, i), f.Property, defs)...)
		}
	}
	for i, fc := range list.FilterControls {
		ctl := fmt.Sprintf("%s: filter_controls[%d]", at, i)
		switch {
		case fc.Relation != "":
			errs = append(errs, ctl+": a list with several entity_types takes property filter controls only")
		case fc.Property == "":
			errs = append(errs, ctl+" must specify a property")
		default:
			errs = append(errs, sharedPropertyProblem(ctl, fc.Property, defs)...)
		}
	}
	return errs
}

func multiTypeCreateFormErrors(at string, list List, cfg *Config) []string {
	var errs []string
	for _, t := range slices.Sorted(maps.Keys(list.CreateForms)) {
		name := list.CreateForms[t]
		form, ok := cfg.Forms[name]
		switch {
		case !slices.Contains(list.EntityTypes, t):
			errs = append(errs, fmt.Sprintf("%s: create_forms names %q, which is not one of its entity_types", at, t))
		case !ok:
			errs = append(errs, fmt.Sprintf("%s: create_forms[%s] references unknown form %q", at, t, name))
		case form.EntityType != t:
			errs = append(errs, fmt.Sprintf("%s: create_forms[%s] form %q creates %q", at, t, name, form.EntityType))
		}
	}
	return errs
}

// sharedPropertyProblem reports prop unless every def stores it with the
// same type, list flag, format and enum values in the same order. A rollup
// is refused: its value is computed per reader after the per-type reads, so
// the merge could not order rows on it.
func sharedPropertyProblem(at, prop string, defs []namedDef) []string {
	var first *metamodel.PropertyDef
	var missing []string
	for _, d := range defs {
		pd, ok := d.def.Properties[prop]
		if !ok {
			missing = append(missing, d.name)
			continue
		}
		switch {
		case pd.Type == metamodel.PropertyTypeRows:
			return []string{fmt.Sprintf("%s names rows property %q, which cannot be used here", at, prop)}
		case pd.Rollup != nil:
			return []string{fmt.Sprintf("%s: rollup property %q cannot be used with several entity_types", at, prop)}
		case first == nil:
			first = &pd
		case !samePropertyShape(*first, pd):
			return []string{fmt.Sprintf("%s: property %q differs between the entity_types "+
				"(type, list, format or enum values)", at, prop)}
		}
	}
	if len(missing) > 0 {
		return []string{fmt.Sprintf("%s: property %q is not declared on %s", at, prop, strings.Join(missing, ", "))}
	}
	return nil
}

// namedDef is an entity type's name with its definition, which does not
// carry the name.
type namedDef struct {
	name string
	def  *metamodel.EntityDef
}

func samePropertyShape(a, b metamodel.PropertyDef) bool {
	return a.Type == b.Type && a.List == b.List && a.Format == b.Format && slices.Equal(a.Values, b.Values) &&
		(a.Rollup == nil) == (b.Rollup == nil) && (a.Sequence == nil) == (b.Sequence == nil)
}

// multiTypeListRefErrors refuses a multi-type list where a setting needs a
// list with one row type: dashboard cards, generated navigation, nav status,
// page tabs, grids, command scopes and action assigns.
func multiTypeListRefErrors(cfg *Config) []string {
	var errs []string
	for _, id := range slices.Sorted(maps.Keys(cfg.Lists)) {
		for _, t := range cfg.Lists[id].EntityTypes {
			if _, ok := cfg.Lists[ListConditionID(id, t)]; ok && cfg.IsMultiTypeList(id) {
				errs = append(errs, fmt.Sprintf("lists: list id %q is also the condition id of list %q for %q",
					ListConditionID(id, t), id, t))
			}
		}
	}
	check := func(at, listID string) {
		if cfg.IsMultiTypeList(listID) {
			errs = append(errs, fmt.Sprintf("%s: list %q has several entity_types, which this setting does not support",
				at, listID))
		}
	}
	for _, ns := range NavStatusEntries(cfg) {
		check(fmt.Sprintf("navigation %q status", ns.Entry.Label), ns.List)
	}
	for _, e := range NavItemsFromEntries(cfg) {
		from := e.Entry.ItemsFrom
		at := fmt.Sprintf("navigation %q items_from", e.Entry.Label)
		check(at, from.List)
		if from.Status != nil {
			check(at+".status", from.Status.List)
		}
		if from.Children != nil {
			check(at+".children", from.Children.List)
			if from.Children.Status != nil {
				check(at+".children.status", from.Children.Status.List)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Pages)) {
		for _, tab := range cfg.Pages[id].Tabs {
			check(fmt.Sprintf("page %q tab %q", id, tab.ID), tab.List)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Grids)) {
		check(fmt.Sprintf("grid %q owners", id), cfg.Grids[id].Owners)
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Commands)) {
		if scope := cfg.Commands[id].AvailableOn; scope != nil {
			for _, l := range scope.Lists {
				check(fmt.Sprintf("command %q available_on", id), l)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Actions)) {
		check(fmt.Sprintf("action %q assign", id), cfg.Actions[id].Assign)
	}
	checkMultiTypeDashboardRefs(cfg, check)
	return errs
}

func checkMultiTypeDashboardRefs(cfg *Config, check func(at, listID string)) {
	for _, d := range cfg.AllDashboards() {
		prefix := "dashboard"
		if d.Name != "" {
			prefix = fmt.Sprintf("dashboards[%s]", d.Name)
		}
		for i, card := range d.Config.Cards {
			check(fmt.Sprintf("%s: card[%d]", prefix, i), card.List)
		}
	}
}

// ListConditionID is the id the `condition:` of a list with several
// entity_types compiles under for one row type. A list with one type
// compiles under its own id.
func ListConditionID(listID, entityType string) string {
	return listID + ":" + entityType
}

// SplitListConditionID reverses [ListConditionID]. An entity type holds no
// colon, so the last one separates the two.
func SplitListConditionID(id string) (listID, entityType string, ok bool) {
	listID, entityType, ok = strings.CutLast(id, ":")
	if !ok {
		return "", "", false
	}
	return listID, entityType, true
}

// SharesProperty reports whether every row type of l declares prop alike
// and stores it: same type, list flag, format and enum values in the same
// order, and no roll-up. Rows of different types can then be filtered and
// sorted on prop as one set.
func (l List) SharesProperty(meta *metamodel.Metamodel, prop string) bool {
	return typesShareProperty(meta, l.RowTypes(), prop)
}

func typesShareProperty(meta *metamodel.Metamodel, types []string, prop string) bool {
	defs := make([]namedDef, 0, len(types))
	for _, t := range types {
		def, ok := meta.GetEntityDef(t)
		if !ok {
			return false
		}
		defs = append(defs, namedDef{name: t, def: def})
	}
	return sharedPropertyProblem("", prop, defs) == nil
}
