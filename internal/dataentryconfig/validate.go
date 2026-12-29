package dataentryconfig

import (
	"fmt"
	"maps"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	// The zone database for app.time_zone, so a host without one (a
	// minimal container) still accepts a valid name.
	_ "time/tzdata"

	"golang.org/x/text/language"
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/httpscheme"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/natsort"
)

// Valid top-level keys in app.yaml
var validTopLevelKeys = map[string]bool{
	"version":      true,
	"app":          true,
	"git":          true,
	"styles":       true,
	"forms":        true,
	"lists":        true,
	"queries":      true,
	"views":        true,
	"entity_views": true,
	"kanbans":      true,
	"calendars":    true,
	"gantts":       true,
	"sankeys":      true,
	"grids":        true,
	"documents":    true,
	"feeds":        true,
	"caldav":       true,
	"dashboard":    true,
	"dashboards":   true,
	"commands":     true,
	"actions":      true,
	"webhooks":     true,
	"navigation":   true,
	"spaces":       true,
	"builtins":     true,
	"pages":        true,
	"palette":      true,

	"next_action_bands":    true,
	"next_action_surfaces": true,
	"next_actions":         true,
	"account":              true,
	"piles":                true,
	"channels":             true,
	"ui":                   true,
	"header_buttons":       true,
	"entity_panels":        true,
	"list_buttons":         true,
	"relation_toggles":     true,
}

// Known typos with suggestions
var knownTypos = map[string]string{
	"form":        "forms",
	"list":        "lists",
	"view":        "views",
	"kanban":      "kanbans",
	"calendar":    "calendars",
	"gantt":       "gantts",
	"sankey":      "sankeys",
	"command":     "commands",
	"style":       "styles",
	"nav":         "navigation",
	"navaigation": "navigation",
}

// Valid filter operators for list/kanban static filters. This is the UI
// operator set the SPA can translate to a wire operator the API evaluates
// (utils/filters.ts OPERATOR_MAP → eq/ne/contains/in/lt/lte/gt/gte) — the
// docs table in docs/data-entry.md "Static Filters" is the same set. `=~`
// (regex, from search/calfeed/CLI filter syntax) was wrongly allowed here
// for months while no layer below could evaluate it: the SPA degraded it
// to `eq` and the config's list silently showed zero rows.
var validFilterOperators = map[string]bool{
	"=":  true,
	"==": true, // alias for "="
	"!=": true,
	"~":  true, // substring, case-insensitive
	"<":  true,
	"<=": true,
	">":  true,
	">=": true,
	"in": true, // comma-separated list, matches any
}

var validSortDirections = map[string]bool{
	"":     true, // default (asc)
	"asc":  true,
	"desc": true,
}

// DisplayNested is the section display mode that renders a two-level
// parent→child tree.
//
// Exported because internal/httpapi matches on it when building the section,
// and one wire value should not be spelled twice across a package boundary.
const DisplayNested = "nested"

// DisplayRelated is the section display mode that renders each entity as one
// row: its title and its fields as trailing values. It suits records shown as
// part of the entry, such as owned subtasks (TKT-QO14GB). The server builds it
// like `list`; only the SPA renders it differently.
const DisplayRelated = "related"

// Valid display modes for view sections
var validSectionDisplayModes = map[string]bool{
	"properties":   true,
	"content":      true,
	"table":        true,
	"list":         true,
	"cards":        true,
	"breakdown":    true,
	DisplayNested:  true,
	DisplayRelated: true,
}

// rowDisplayModes are the section displays whose rows show an entity's type
// label or ID, the only ones where `hide_type` and `hide_id` mean something.
var rowDisplayModes = map[string]bool{
	"list":        true,
	"cards":       true,
	"content":     true,
	DisplayNested: true,
}

// Valid render modes for a view section and its fields (TKT-HOIX1). Empty is
// also accepted everywhere and means "inherit", resolving to RenderDisplay.
var validSectionRenderModes = map[string]bool{
	RenderDisplay: true,
	RenderInput:   true,
}

// Section display modes that actually render `fields`. `render` on any other
// mode is inert — warned about, not rejected (RR-675AA0), so switching a
// section's display mode mid-edit isn't a hard config-load failure.
//
// `content` is deliberately absent even though the server BUILDS fields for it:
// a traverse-sourced content section shares a builder arm with `cards`
// (`sections.go`, `case "content", "cards":`), so its rows carry resolved
// SectionFieldData on the wire. The SPA's content-card template renders only
// the markdown body and ignores them, so those fields are inert payload. This
// map tracks what is RENDERED, which is what an operator setting `render:`
// cares about — not what the builder happens to populate. Do not "fix" the
// mismatch by adding `content` here; that would suppress a warning the
// operator needs.
var sectionDisplayModesRenderingFields = map[string]bool{
	"properties":   true,
	"list":         true,
	"cards":        true,
	DisplayRelated: true,
}

// sectionFieldWidgetTypes is the widget → accepted-property-types table for a
// view section field's `widget:` override (TKT-3R7RF3).
//
// This is an INDEPENDENT literal, deliberately not derived from
// metamodel.ResolveWidgetFromType (RR-Z0GGTO). That function is the table-cell
// resolver and has no `file` case — deriving from it would reject
// `widget: file` on a `file` property, which is legal here. It also predates
// the list/values precedence the SPA applies, and the two have already
// drifted.
//
// The authority this DOES mirror is the SPA registry's supportedPropertyTypes
// (frontend/src/widgets/registry.ts). The two are kept honest by a paired
// fixture asserted from both languages — see widgetTableFixture in
// widget_table_test.go and the matching Vitest test.
//
// This map is only the TYPE half of the rule. It is NOT sufficient on its own:
// the SPA's defaultWidgetFor dispatches on (list, values, type) IN THAT ORDER
// (registry.ts:19-28, an order its own comment marks load-bearing per
// RR-0Z1P6), so a table keyed on type alone is narrower than the dispatch it
// claims to mirror. widgetAcceptsProperty applies the higher-precedence rules
// first; see its godoc.
var sectionFieldWidgetTypes = map[string][]string{
	WidgetText:        {metamodel.PropertyTypeString},
	WidgetTextarea:    {metamodel.PropertyTypeString},
	WidgetNumber:      {metamodel.PropertyTypeInteger, metamodel.PropertyTypeDecimal},
	WidgetCheckbox:    {metamodel.PropertyTypeBoolean},
	WidgetDate:        {metamodel.PropertyTypeDate},
	WidgetDatetime:    {metamodel.PropertyTypeDatetime},
	WidgetSelect:      {metamodel.PropertyTypeEnum, metamodel.PropertyTypeString},
	WidgetMultiSelect: {metamodel.PropertyTypeEnum, metamodel.PropertyTypeString},
	WidgetRrule:       {metamodel.PropertyTypeRrule},
	WidgetFile:        {metamodel.PropertyTypeFile},
	WidgetExternalRef: {metamodel.PropertyTypeExternalRef},
	WidgetURL:         {metamodel.PropertyTypeString},
	WidgetRows:        {metamodel.PropertyTypeRows},
}

// widgetAcceptsProperty reports whether a widget can render a property, and if
// not, why — the reason becomes the operator's error message.
//
// The order of the checks mirrors the SPA's defaultWidgetFor dispatch
// (registry.ts:19-28), because a validator that models a narrower key than the
// renderer will accept config the renderer then handles differently:
//
//  1. `list: true` → only multi-select. This is the highest-precedence rule in
//     the SPA and the one with teeth: a list property rendered through, say,
//     TextareaWidget goes through useStringValue, so the array is flattened to
//     a string and the auto-save PATCHes a SCALAR over a list. That is silent
//     data corruption authorized by a config line the server called valid.
//  2. a value set (`values:`, or a custom type with values) → only the
//     select-family. A free-text widget over a constrained set lets an operator
//     type anything; the write validator would reject it later, but the config
//     should not have promised the control in the first place.
//  3. otherwise the plain type table above.
//
// Custom types are resolved by LOOKUP in meta.Types, not by excluding a
// hardcoded list of built-ins. An earlier version negated a builtin-name list,
// which accepted any undeclared type name as enum-like and could not tell a
// value-less custom type from a real enum.
func widgetAcceptsProperty(
	widget string, pd metamodel.PropertyDef, meta *metamodel.Metamodel,
) (ok bool, reason string) {
	if pd.List {
		if widget == WidgetMultiSelect {
			return true, ""
		}
		return false, fmt.Sprintf(
			"%q is a list property, which only %q can render", widget, WidgetMultiSelect)
	}
	if widgetPropertyHasValues(pd, meta) {
		if widget == WidgetSelect || widget == WidgetMultiSelect {
			return true, ""
		}
		return false, fmt.Sprintf(
			"the property has a fixed value set, which only %q or %q can render",
			WidgetSelect, WidgetMultiSelect)
	}
	accepted := sectionFieldWidgetTypes[widget]
	if slices.Contains(accepted, pd.Type) {
		return true, ""
	}
	return false, fmt.Sprintf("widget %q accepts: %s", widget, strings.Join(accepted, ", "))
}

// widgetPropertyHasValues reports whether a property is constrained to a fixed
// value set — either inline (`values:`) or via a custom type declared under
// `types:` that carries values. Mirrors the membership test in
// metamodel.ResolveWidgetFromType, which likewise requires len(Values) > 0 so a
// value-less custom type is not mistaken for an enum.
func widgetPropertyHasValues(pd metamodel.PropertyDef, meta *metamodel.Metamodel) bool {
	if len(pd.Values) > 0 {
		return true
	}
	if meta == nil {
		return false
	}
	ct, ok := meta.Types[pd.Type]
	return ok && len(ct.Values) > 0
}

// validateSectionFieldWidget checks each field's `widget:` override: the name
// must be registered, and it must accept the property's declared type.
//
// Called OUTSIDE the source-resolution guards for the name check, which needs
// no metamodel knowledge (the RR-4ICH8M lesson). The type-compatibility half
// necessarily needs the property's definition, so it is skipped — not failed —
// when the property is unknown; inertWidgetWarnings reports that case instead.
//
// `widget: file` is additionally rejected outside a `properties` section
// (RR-NGY84F): only the entry mount site passes `:attachments` to
// SectionEditForm, so a FileWidget forced into a cards/list row would render
// with no attachments at all. Failing at config load beats rendering a widget
// that cannot work.
func validateSectionFieldWidget(
	viewID string, i int, s ViewSection, eDef *metamodel.EntityDef,
	meta *metamodel.Metamodel,
) []string {
	var errs []string
	for j, f := range s.Fields {
		if f.Widget == "" {
			continue
		}
		if _, known := sectionFieldWidgetTypes[f.Widget]; !known {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] field[%d] has invalid widget %q (valid: %s)",
				viewID, i, j, f.Widget, strings.Join(slices.Sorted(maps.Keys(sectionFieldWidgetTypes)), ", ")))
			continue
		}
		// Property compatibility BEFORE the display-mode rule: a field can
		// violate both, and reporting the surface rule first would send the
		// operator to fix the display mode only to hit a second, different
		// error on the next load.
		var typeErr string
		if eDef != nil {
			if pd, ok := eDef.Properties[f.Property]; ok {
				if accepted, reason := widgetAcceptsProperty(f.Widget, pd, meta); !accepted {
					typeErr = fmt.Sprintf(
						"view %q: section[%d] field[%d] sets widget %q on property %q of type %q: %s",
						viewID, i, j, f.Widget, f.Property, pd.Type, reason)
				}
			}
			// An unknown property is NOT an error here — inertWidgetWarnings
			// reports it, since there is no type to check against.
		}
		if typeErr != "" {
			errs = append(errs, typeErr)
			continue
		}
		if f.Widget == WidgetFile && s.Display != "properties" {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] field[%d] sets widget: file on display mode %q; "+
					"the file widget is only supported on display: properties",
				viewID, i, j, s.Display))
		}
	}
	return errs
}

// validateSectionCreate checks a section's opt-in `create:` block (TKT-R4BMJM).
//
// Everything here is an allowlist: a value not named is refused rather than
// tolerated. An operator who opts a section in has asserted something, so a
// block that cannot work is a load error rather than a silently missing button —
// a missing button gives them nothing to debug.
//
// Template EXISTENCE is deliberately not checked. This package has no
// filesystem (ValidateConfig takes only config + metamodel), and plumbing a
// templater through every caller to reach it would be a far wider change than
// the check is worth. A stale variant name degrades to the form's default
// template, which is the same behavior a form-level template typo already has.
func validateSectionCreate(
	viewID string, i int, s ViewSection, view ViewConfig, cfg *Config, meta *metamodel.Metamodel,
) []string {
	if s.Create == nil {
		return nil
	}
	var errs []string

	if f := s.Create.Flow; f != "" && f != SectionCreateFlowModal && f != SectionCreateFlowPage {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] create.flow %q is invalid (valid: %s, %s)",
			viewID, i, f, SectionCreateFlowModal, SectionCreateFlowPage))
	}
	for _, p := range s.Create.In {
		if p != SectionCreateInSection && p != SectionCreateInHeader {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] create.in contains %q (valid: %s, %s)",
				viewID, i, p, SectionCreateInSection, SectionCreateInHeader))
		}
	}

	// The relation is what a created entity gets linked by, so a section with
	// no single originating relation cannot offer the affordance at all.
	// Refused here rather than dropped at render time, because the operator
	// explicitly asked for a button they would otherwise never see.
	relation, linkAs, ok := SectionOriginRelation(view, s)
	if !ok {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] declares create but no single relation fills it — "+
				"create needs a section collected by one non-recursive traverse rule from entry",
			viewID, i))
		return errs
	}

	relDef, found := meta.GetRelationDef(relation)
	if !found {
		// The traverse validator already reported the unknown relation; adding
		// a second error for the same root cause would just be noise.
		return errs
	}
	reachable := relDef.To
	if linkAs == "from" {
		reachable = relDef.From
	}
	for typeName := range s.Create.Types {
		if !slices.Contains(reachable, typeName) {
			slices.Sort(reachable)
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] create.types names %q, which relation %q cannot reach (valid: %s)",
				viewID, i, typeName, relation, strings.Join(reachable, ", ")))
			continue
		}
		// A type with no create form is dropped by the runtime derivation, so
		// an override naming one would load cleanly and then produce nothing.
		if !hasCreateForm(cfg, typeName) {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] create.types names %q, which has no form to create it",
				viewID, i, typeName))
		}
	}

	// A section whose relation reaches nothing creatable can never render a
	// button, so the whole block is inert — worth saying once, at the block
	// level, rather than leaving the operator to infer it.
	if !slices.ContainsFunc(reachable, func(t string) bool { return hasCreateForm(cfg, t) }) {
		slices.Sort(reachable)
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] declares create but no type reachable by relation %q has a form to create it (reachable: %s)",
			viewID, i, relation, strings.Join(reachable, ", ")))
	}

	return errs
}

// hasCreateForm reports whether any form exists for the given entity type.
//
// Deliberately LOOSER than the runtime resolver, and only in the safe
// direction. `viewsHandler.createFormForType` prefers a non-edit form and falls
// back to an edit-mode one — which works for creation when no entity id is
// supplied (RR-KGCF61 settled that on TKT-OMUD56) — so "a form exists for this
// type" and "a form resolves for this type" agree on every input. If the
// resolver ever narrowed, this would accept a section the resolver renders
// empty; the runtime derivation is authoritative and drops the type, so the
// failure would be a missing button rather than a broken one.
func hasCreateForm(cfg *Config, entityType string) bool {
	for _, f := range cfg.Forms {
		if f.EntityType == entityType {
			return true
		}
	}
	return false
}

// validateSectionHideIdentity refuses `hide_type` and `hide_id` on a section
// that renders no such label, so the key is never silently dead.
func validateSectionHideIdentity(viewID string, i int, s ViewSection) []string {
	if !s.HideType && !s.HideID {
		return nil
	}
	if s.Source == "entry" || !rowDisplayModes[s.Display] {
		return []string{fmt.Sprintf(
			"view %q: section[%d] sets hide_type or hide_id, which only apply to a "+
				"list, cards, content or nested section over a collection", viewID, i)}
	}
	if s.HideType && s.Display == DisplayNested {
		return []string{fmt.Sprintf(
			"view %q: section[%d] sets hide_type on a nested section, which shows no type label", viewID, i)}
	}
	return nil
}

// validateSectionHideEmptyFields refuses `hide_empty_fields` outside an entry
// properties section, the only one whose fields are the entry's own.
func validateSectionHideEmptyFields(viewID string, i int, s ViewSection) []string {
	if !s.HideEmptyFields || (s.Source == "entry" && s.Display == "properties") {
		return nil
	}
	return []string{fmt.Sprintf(
		"view %q: section[%d] sets hide_empty_fields, which only applies to a "+
			"properties section with source: entry", viewID, i)}
}

// validateSectionHideEmpty refuses `hide_empty` (TKT-JT101B) where it contradicts the
// rest of the section. Each refusal names the conflicting key, because the
// alternative is a section that silently does one of the two things the
// author wrote.
func validateSectionHideEmpty(viewID string, i int, s ViewSection) []string {
	if !s.HideEmpty {
		return nil
	}
	var errs []string
	// The empty message only ever shows on an empty section, which
	// hide_empty removes. Setting both means one of them is dead.
	if s.EmptyMessage != "" {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] sets both hide_empty and empty_message; "+
				"a hidden section shows no message (remove one of them)",
			viewID, i))
	}
	// An empty section is where a create button is most needed. Hiding it
	// would remove the only way to add the first entity from this view.
	if s.Create != nil {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] sets both hide_empty and create; "+
				"hiding the empty section would also hide its create button",
			viewID, i))
	}
	// A section on the entry shows the entry's own properties or body. It
	// has no collection that could be empty. A section with no source would
	// read a collection that never exists, so it would always hide.
	switch s.Source {
	case "entry":
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] sets hide_empty on source: entry, which is never empty; "+
				"use hide_empty_fields to leave out its empty fields",
			viewID, i))
	case "":
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] sets hide_empty but no source; hide_empty needs a collected source",
			viewID, i))
	}
	return errs
}

// validateSectionRender checks the section-level `render:` and each field's,
// independently of whether the section's source resolves (RR-4ICH8M).
func validateSectionRender(viewID string, i int, s ViewSection) []string {
	var errs []string
	if s.Render != "" && !validSectionRenderModes[s.Render] {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] has invalid render mode %q (valid: %s)",
			viewID, i, s.Render, joinMapKeys(validSectionRenderModes)))
	}
	for j, f := range s.Fields {
		if f.Render != "" && !validSectionRenderModes[f.Render] {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] field[%d] has invalid render mode %q (valid: %s)",
				viewID, i, j, f.Render, joinMapKeys(validSectionRenderModes)))
		}
	}
	return errs
}

// Valid display modes for dashboard cards
var validDashboardDisplayModes = map[string]bool{
	"count":     true,
	"table":     true,
	"breakdown": true,
	"matrix":    true,
	"ratio":     true,
	"sum":       true,
	"avg":       true,
	"min":       true,
	"max":       true,
	"line":      true,
}

var validCommandContexts = map[string]bool{
	"entity": true,
	"list":   true,
	"view":   true,
	"global": true,
}

var validRelationDirections = map[Direction]bool{
	"":                true, // default (outgoing)
	DirectionOutgoing: true,
	DirectionIncoming: true,
}

var validRelationWidgets = map[string]bool{
	"":                true, // default (auto-detect from cardinality)
	WidgetSelect:      true,
	WidgetMultiSelect: true,
	WidgetCards:       true,
}

// ValidateConfig performs comprehensive validation of a data-entry config.
// It returns a ConfigValidationError containing all validation issues,
// or nil if the config is valid.
func ValidateConfig(data []byte, cfg *Config, meta *metamodel.Metamodel) error {
	// Abstract type names expand first, so every check below and every
	// consumer of cfg sees only concrete types.
	expandAbstractTypes(cfg, meta)

	errs := normalizeListTypes(cfg, meta)

	// Phase 1: Structural validation (unknown keys)
	errs = append(errs, checkUnknownKeys(data)...)

	// Phase 2: Semantic validation (cross-references, types, etc.)
	errs = append(errs, validateNavigation(cfg)...)
	errs = append(errs, validateNavItemsFrom(cfg, meta)...)
	errs = append(errs, validateSpaces(cfg, meta)...)
	errs = append(errs, validateAllBuiltins(cfg)...)
	errs = append(errs, validatePages(cfg, meta)...)
	errs = append(errs, validateForms(cfg, meta)...)
	errs = append(errs, validateLists(cfg, meta)...)
	errs = append(errs, validateListsGroupBy(cfg, meta)...)
	errs = append(errs, validateQueries(cfg, meta)...)
	errs = append(errs, validateViews(cfg, meta)...)
	errs = append(errs, validateEntityViews(cfg, meta)...)
	errs = append(errs, validateKanbans(cfg, meta)...)
	errs = append(errs, validateCalendars(cfg, meta)...)
	errs = append(errs, validateGantts(cfg, meta)...)
	errs = append(errs, validateSankeys(cfg, meta)...)
	errs = append(errs, validateGrids(cfg, meta)...)
	errs = append(errs, validateDashboard(cfg, meta)...)
	errs = append(errs, validateCommands(cfg, meta)...)
	errs = append(errs, validateActions(cfg, meta)...)
	errs = append(errs, validateAssigns(cfg, meta)...)
	errs = append(errs, validateUISections(data, cfg)...)
	errs = append(errs, validateWebhooks(cfg, meta)...)
	errs = append(errs, validateApp(cfg, meta)...)
	errs = append(errs, validateDocuments(cfg)...)
	errs = append(errs, validateFeeds(cfg, meta)...)
	errs = append(errs, validateCalDAV(cfg, meta)...)
	errs = append(errs, validatePaletteConfig(cfg)...)
	errs = append(errs, validateStyles(cfg, meta)...)
	errs = append(errs, validateNextActions(cfg, meta)...)
	errs = append(errs, validateQueryScopes(cfg, meta)...)
	errs = append(errs, validateNavEntities(cfg, meta)...)
	errs = append(errs, validateAccount(data, cfg, meta)...)
	errs = append(errs, llmUnknownKeys(data)...)
	errs = append(errs, validatePiles(data, cfg, meta)...)
	errs = append(errs, validateRelationToggles(data, cfg, meta)...)
	errs = append(errs, headerButtonsUnknownKeys(data)...)
	errs = append(errs, entityPanelsUnknownKeys(data)...)
	errs = append(errs, listButtonsUnknownKeys(data)...)
	errs = append(errs, validateChannelsShape(data, cfg)...)
	errs = append(errs, validateCrossReferences(cfg)...)
	errs = append(errs, multiTypeListRefErrors(cfg)...)

	if len(errs) > 0 {
		errs = explainAbstractTypes(errs, meta)
		natsort.Strings(errs)
		return &ConfigValidationError{Errors: errs}
	}
	return nil
}

// checkUnknownKeys detects unknown top-level keys in the config YAML.
func checkUnknownKeys(data []byte) []string {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil // struct unmarshal already caught this
	}

	var errs []string
	for key := range raw {
		if validTopLevelKeys[key] || isMovedTopLevelKey(key) {
			continue
		}
		// An underscore-prefixed key holds a YAML anchor and is not config.
		// Strict key checking is what makes config typos loud, but it also
		// rejects the only place an author can PUT a shared anchor: YAML
		// resolves anchors at parse time, so the definition has to live
		// somewhere in the document, and every real key is already claimed.
		// The underscore marks intent explicitly rather than inferring it.
		//
		// Narrowed to keys that do NOT shadow a real section name: `_kanbans`
		// is far more likely to be a block someone commented out by prefixing
		// it than an anchor holder, and silently ignoring that would defeat
		// the check it is an exception to.
		if strings.HasPrefix(key, "_") && !validTopLevelKeys[strings.TrimPrefix(key, "_")] {
			continue
		}
		if suggestion, ok := knownTypos[key]; ok {
			errs = append(errs, fmt.Sprintf("unknown key %q (did you mean %q?)", key, suggestion))
		} else {
			keys := slices.Sorted(maps.Keys(validTopLevelKeys))
			errs = append(errs, fmt.Sprintf("unknown key %q (valid keys: %s)", key, strings.Join(keys, ", ")))
		}
	}
	return errs
}

// validateNavigation validates navigation entries: the top-level tree and
// the tree of every space, so an entry inside a space is held to exactly the
// rules of a top-level one. An error from a space's tree names the space.
func validateNavigation(cfg *Config) []string {
	var errs []string
	for _, tree := range NavigationTrees(cfg) {
		treeErrs := validateNavTree(tree.Entries, cfg)
		if tree.Space != "" {
			for i, e := range treeErrs {
				treeErrs[i] = fmt.Sprintf("spaces[%s]: %s", tree.Space, e)
			}
		}
		errs = append(errs, treeErrs...)
	}
	return errs
}

// validateNavTree validates one navigation tree.
func validateNavTree(entries []NavigationEntry, cfg *Config) []string {
	var errs []string

	for _, nav := range entries {
		if nav.IsGroup() {
			for _, child := range nav.Items {
				if child.IsGroup() {
					errs = append(errs, fmt.Sprintf(
						"navigation: group %q contains nested group %q (nested groups are not supported)",
						nav.Group, child.Group))
				}
			}
		}
	}

	errs = append(errs, validateNavEntitiesPlacement(entries)...)
	errs = append(errs, validateNavMains(entries)...)

	// Validate list references in navigation
	for _, nav := range entries {
		errs = append(errs, validateNavEntry(nav, cfg)...)
	}

	return errs
}

func validateNavEntry(nav NavigationEntry, cfg *Config) []string {
	var errs []string

	// The name itself is checked for groups too, so a typo is reported even on
	// an entry that will also be rejected for having an icon at all.
	label := nav.Label
	if label == "" {
		label = nav.Group
	}
	if label == "" {
		label = nav.Entities
	}
	errs = append(errs, validateIconName(nav.Icon, fmt.Sprintf("navigation %q", label))...)
	errs = append(errs, validateNavEntitiesShape(nav)...)

	for _, e := range navTargetErrors(nav, cfg, "") {
		errs = append(errs, "navigation: "+e)
	}

	errs = append(errs, validateNavOpen(nav, label)...)
	errs = append(errs, validateNavWeight(nav, label)...)
	errs = append(errs, validateNavStatus(nav, label, cfg)...)
	if nav.Pile != "" && strings.TrimSpace(nav.Pile) != nav.Pile {
		errs = append(errs, fmt.Sprintf(
			"navigation: pile %q has leading or trailing spaces (pile names are trimmed, so it would never match)",
			nav.Pile))
	}

	if nav.IsGroup() {
		// A group is a container, not a destination — there is nothing for a
		// permission to gate, and a gated group would be ambiguous with the
		// empty-group rule (a group disappears on its own once every child is
		// filtered out). Rejecting is clearer than silently ignoring it.
		// Same reasoning as permission: a group renders as a bare section
		// title with no icon slot, so an icon here would be silently dropped.
		if nav.Icon != "" {
			errs = append(errs, fmt.Sprintf(
				"navigation: group %q cannot have an icon (a group renders as a section "+
					"title; set icon on its items instead)", nav.Group))
		}
		if nav.Permission != "" {
			errs = append(errs, fmt.Sprintf(
				"navigation: group %q cannot have a permission (set it on the items instead; "+
					"a group is hidden automatically when all its items are)", nav.Group))
		}
		for _, child := range nav.Items {
			errs = append(errs, validateNavEntry(child, cfg)...)
		}
	}

	return errs
}

// navTargetErrors checks that the view an entry opens exists. The messages
// carry no prefix, so a navigation entry and a space home can each name
// themselves.
//
// anchorType is the entity_type of the page whose tab this is, and "" for a
// navigation entry, a space home and a tab of a plain page. Only a tab of an
// entity page has an anchor to give an entity-anchored document or an entity
// dashboard; validateAnchoredScope checks that tab's view instead.
func navTargetErrors(nav NavigationEntry, cfg *Config, anchorType string) []string {
	errs := unknownNavRefs(nav, cfg)
	if e := dashboardRefError(nav.Dashboard, cfg); e != "" {
		errs = append(errs, e)
	} else if d, ok := cfg.Dashboards[string(nav.Dashboard)]; ok && d.IsEntityDashboard() && anchorType == "" {
		errs = append(errs, fmt.Sprintf(
			"dashboard %q has entity_type %q so it cannot be a navigation entry "+
				"(it is shown as a scope: root tab of an entity page of that type)",
			string(nav.Dashboard), d.EntityType))
	}
	if nav.Page != "" {
		page, ok := cfg.Pages[nav.Page]
		switch {
		case !ok:
			errs = append(errs, fmt.Sprintf("references unknown page %q", nav.Page))
		case page.IsEntityPage():
			// An entity page needs an entity id in its URL, and a navigation
			// entry has none to supply, like an entity-anchored document.
			errs = append(errs, fmt.Sprintf(
				"page %q has entity_type %q so it cannot be a navigation destination "+
					"(it opens from an entity, at /p/%s/<id>)", nav.Page, page.EntityType, nav.Page))
		}
	}
	if nav.Action != "" {
		if a, ok := cfg.Actions[nav.Action]; !ok {
			errs = append(errs, fmt.Sprintf("references unknown action %q", nav.Action))
		} else if a.AvailableOn != nil {
			errs = append(errs, entityBoundActionRefError("navigation", nav.Action))
		}
	}
	if nav.Document != "" {
		doc, ok := cfg.Documents[nav.Document]
		switch {
		case !ok:
			errs = append(errs, fmt.Sprintf("references unknown document %q", nav.Document))
		case !doc.IsStandalone() && anchorType == "":
			// An entity-anchored document needs an entry id in its URL, and a
			// sidebar entry has no entity to supply one. Rejecting at config
			// load beats emitting a link that always 400s.
			errs = append(errs, fmt.Sprintf(
				"document %q has entity_type %q so it cannot be a navigation entry "+
					"(only documents without entity_type can; they render at /document/%s)",
				nav.Document, doc.EntityType, nav.Document))
		}
	}
	return errs
}

// validateNavWeight checks `weight:` on one navigation entry. A main entry
// becomes a phone tab, so it must open one destination as a page: not a
// group, an action, an `entities:` entry or a flyout.
func validateNavWeight(nav NavigationEntry, label string) []string {
	switch nav.Weight {
	case "":
		return nil
	case NavWeightMain:
	default:
		return []string{fmt.Sprintf("navigation %q: unknown weight %q (valid: %s)", label, nav.Weight, NavWeightMain)}
	}
	switch {
	case nav.IsGroup():
		return []string{fmt.Sprintf("navigation: group %q cannot have weight main (set it on an item)", nav.Group)}
	case nav.Open == NavOpenFlyout:
		return []string{fmt.Sprintf("navigation %q: weight main is not supported with open: flyout "+
			"(a tab opens a page)", label)}
	case navMainDest(nav) == "":
		return []string{fmt.Sprintf("navigation %q: weight main needs a destination entry "+
			"(a list, kanban, calendar, gantt, sankey, grid, document, page, dashboard, search, settings, "+
			"analysis or pile)", label)}
	}
	return nil
}

// navMainDest is the destination a main entry opens, as "kind:name", or ""
// for an entry that cannot be a main entry.
func navMainDest(nav NavigationEntry) string {
	for _, d := range []struct{ kind, name string }{
		{"list", nav.List}, {"kanban", nav.Kanban}, {"calendar", nav.Calendar}, {"gantt", nav.Gantt},
		{"sankey", nav.Sankey}, {"grid", nav.Grid}, {"document", nav.Document}, {"page", nav.Page},
		{"pile", nav.Pile},
	} {
		if d.name != "" {
			return d.kind + ":" + d.name
		}
	}
	switch {
	case nav.Dashboard.IsSet():
		return "dashboard:" + string(nav.Dashboard)
	case nav.Search:
		return "search:"
	case nav.Settings:
		return "settings:"
	case nav.Analysis:
		return "analysis:"
	}
	return ""
}

// validateNavMains checks the main entries of one navigation tree, group
// items included: at most [NavMainMax], no two with the same destination,
// and none on a list that another entry opens as a flyout, since a client
// does not keep in reach an entry that opens in a region.
func validateNavMains(entries []NavigationEntry) []string {
	var errs []string
	flyouts := map[string]bool{}
	seen := map[string]bool{}
	n := 0
	var walk func([]NavigationEntry)
	walk = func(es []NavigationEntry) {
		for _, e := range es {
			if e.Open == NavOpenFlyout && e.List != "" {
				flyouts[e.List] = true
			}
			walk(e.Items)
		}
	}
	walk(entries)
	var check func([]NavigationEntry)
	check = func(es []NavigationEntry) {
		for _, e := range es {
			check(e.Items)
			if e.Weight != NavWeightMain || e.IsGroup() || e.Open == NavOpenFlyout {
				continue
			}
			dest := navMainDest(e)
			if dest == "" {
				continue
			}
			n++
			if seen[dest] {
				errs = append(errs, fmt.Sprintf("navigation %q: another main entry opens the same destination", e.Label))
			}
			seen[dest] = true
			if e.List != "" && flyouts[e.List] {
				errs = append(errs, fmt.Sprintf(
					"navigation %q: weight main on list %q, which another entry opens as a flyout", e.Label, e.List))
			}
		}
	}
	check(entries)
	if n > NavMainMax {
		errs = append(errs, fmt.Sprintf("navigation: %d entries have weight main (at most %d)", n, NavMainMax))
	}
	return errs
}

// validateNavOpen checks `open:` on a navigation entry.
func validateNavOpen(nav NavigationEntry, label string) []string {
	switch nav.Open {
	case "", NavOpenPage:
		return nil
	case NavOpenFlyout:
		if nav.List == "" && nav.Dashboard.Name() == "" {
			return []string{fmt.Sprintf(
				"navigation %q: open: flyout is only supported on a list entry or named dashboard", label)}
		}
		return nil
	default:
		return []string{fmt.Sprintf(
			"navigation %q: unknown open %q (valid: %s, %s)", label, nav.Open, NavOpenPage, NavOpenFlyout)}
	}
}

// validateNavStatus checks `status:` on a navigation entry. The rule
// conditions are compiled separately, with the view conditions, because
// compiling needs the metamodel.
func validateNavStatus(nav NavigationEntry, label string, cfg *Config) []string {
	if len(nav.Status) == 0 {
		return nil
	}
	if nav.Page != "" {
		if errs := validatePageStatus(nav, label, cfg); len(errs) > 0 {
			return errs
		}
	} else if nav.List == "" {
		return []string{fmt.Sprintf(
			"navigation %q: status is only supported on a list or page entry", label)}
	}
	var errs []string
	if len(nav.Status) > NavStatusMaxRules {
		errs = append(errs, fmt.Sprintf(
			"navigation %q: status has %d rules (at most %d)", label, len(nav.Status), NavStatusMaxRules))
	}
	for i, rule := range nav.Status {
		switch rule.Tone {
		case NavStatusToneNew, NavStatusToneInfo, NavStatusToneWarning, NavStatusToneError, NavStatusToneSuccess:
		default:
			errs = append(errs, fmt.Sprintf(
				"navigation %q: status[%d]: unknown tone %q (valid: %s, %s, %s, %s, %s)", label, i, rule.Tone,
				NavStatusToneNew, NavStatusToneInfo, NavStatusToneWarning, NavStatusToneError, NavStatusToneSuccess))
		}
		if strings.TrimSpace(rule.Label) == "" {
			errs = append(errs, fmt.Sprintf("navigation %q: status[%d]: label is required", label, i))
		}
	}
	return errs
}

// validateSidePanelSections checks a form's side-panel sections: `span` on
// their fields, and the section keys a side panel cannot honor.
//
// Side panels reuse ViewSection/ViewSectionField and render through the same
// buildSections path as a view, so a span authored there reaches the wire — but
// no other validator descends into form.SidePanel, so it would otherwise go
// unchecked. Nil panel is the common case and yields nothing.
func validateSidePanelSections(formID string, panel *SidePanelConfig) []string {
	if panel == nil {
		return nil
	}
	var errs []string
	for i, sec := range panel.Sections {
		// A side panel has no wire field for a nested tree
		// (v1.SidePanelSection carries Fields and Entities only), so
		// `display: nested` there would build a tree that is dropped on the
		// way out — a section with a heading and nothing in it, no error.
		// Refuse it instead. Plumbing Tree through the side panel is the
		// alternative, but nothing has asked for a tree in a 300px panel.
		if sec.Display == DisplayNested {
			errs = append(errs, fmt.Sprintf(
				"form %q: side_panel section[%d] uses display: %s, which a side panel cannot render",
				formID, i, DisplayNested))
		}
		// The side-panel path never omits sections, so hide_empty would do
		// nothing there (TKT-JT101B). It is not added because a side-panel
		// section collected from the entry carries Add and Link buttons,
		// which would disappear with it.
		if sec.HideEmpty {
			errs = append(errs, fmt.Sprintf(
				"form %q: side_panel section[%d] sets hide_empty, which a side panel does not support",
				formID, i))
		}
		if sec.HideType || sec.HideID {
			errs = append(errs, fmt.Sprintf(
				"form %q: side_panel section[%d] sets hide_type or hide_id, which a side panel does not support",
				formID, i))
		}
		if sec.HideEmptyFields {
			errs = append(errs, fmt.Sprintf(
				"form %q: side_panel section[%d] sets hide_empty_fields, which a side panel does not support",
				formID, i))
		}
		if sec.Permission != "" {
			errs = append(errs, fmt.Sprintf(
				"form %q: side_panel section[%d] sets permission, which a side panel does not support",
				formID, i))
		}
		errs = append(errs, refuseSidePanelTableKeys(formID, i, sec)...)
		for j, f := range sec.Fields {
			errs = append(errs, validateSpan(f.Span,
				fmt.Sprintf("form %q: side_panel section[%d] field[%d]", formID, i, j))...)
		}
	}
	return errs
}

// validateForms validates form definitions.
func validateForms(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for formID, form := range cfg.Forms {
		entDef, ok := meta.GetEntityDef(form.EntityType)
		if !ok {
			errs = append(errs, fmt.Sprintf("form %q: unknown entity type %q", formID, form.EntityType))
			continue
		}

		// A form is single-page OR a wizard, never both.
		hasFlat := len(form.Fields) > 0 || len(form.Relations) > 0
		if len(form.Steps) > 0 && hasFlat {
			errs = append(errs, fmt.Sprintf(
				"form %q: a form may define either top-level fields/relations OR steps, not both",
				formID))
		}

		// Flat (single-page) fields/relations.
		for i, f := range form.Fields {
			errs = append(errs, validateFormField(formID, "", i, f, form.EntityType, entDef, meta, false)...)
		}
		for i, r := range form.Relations {
			errs = append(errs, validateFormRelation(formID, "", i, r, form.EntityType, meta)...)
		}

		// Wizard steps: each step's fields/relations reuse the same checks.
		for si, step := range form.Steps {
			ctx := fmt.Sprintf("step[%d] ", si)
			if step.Title == "" {
				errs = append(errs, fmt.Sprintf("form %q: %shas no title", formID, ctx))
			}
			for i, f := range step.Fields {
				errs = append(errs, validateFormField(
					formID, ctx, i, f, form.EntityType, entDef, meta, step.VisibleWhen != "")...)
			}
			for i, r := range step.Relations {
				errs = append(errs, validateFormRelation(formID, ctx, i, r, form.EntityType, meta)...)
			}
		}

		errs = append(errs, checkRelationDefaults(formID, form, meta)...)

		// Side-panel sections carry ViewSectionField, the same struct used by
		// views — so they carry `span` too, and executeSidePanel renders them
		// through the same buildSections path. Nothing else in this file
		// descends into form.SidePanel, so without this a bad span there is
		// accepted in silence: exactly the failure validateSpan exists to
		// prevent, on a real config path.
		//
		// Scoped to span deliberately. Side-panel property names have never
		// been validated either, and fixing that is a wider behavior change
		// (it could start rejecting configs that load today) that belongs in
		// its own ticket rather than riding along with a layout PR.
		errs = append(errs, validateSidePanelSections(formID, form.SidePanel)...)
		errs = append(errs, validateSidePanelMentions(formID, form.SidePanel)...)
	}

	return errs
}

// deprecatedSelectWidget refuses an explicit `widget: select` or `widget:
// multi-select` on a form property field. The form derives both from the
// schema, so the line can only agree with the derived control or contradict
// it. The message says which line to remove and what the form shows instead.
// A relation's `widget:` is a real choice and is not checked here.
func deprecatedSelectWidget(formID, ctx string, i int, f FormField) []string {
	if f.Widget != WidgetSelect && f.Widget != WidgetMultiSelect {
		return nil
	}
	return []string{fmt.Sprintf(
		"form %q: %sfield[%d] property %q: \"widget: %s\" is deprecated; "+
			"remove the \"widget: %s\" line from this field. Without it the form picks the control "+
			"from the schema: a select for a property with values, a multi-select for a list property",
		formID, ctx, i, f.Property, f.Widget, f.Widget)}
}

// validateFormField checks one form field against the metamodel. ctx is an
// optional location prefix (e.g. "step[0] ") so wizard and flat forms share
// the rule set while keeping distinct error messages.
// stepConditional reports whether the field's enclosing wizard step carries a
// `visible_when`. A field on a conditional step can be hidden without a
// `visible_when` of its own, so `clear_when_hidden` still applies to it.
func validateFormField(
	formID, ctx string, i int, f FormField, entityType string,
	entDef *metamodel.EntityDef, meta *metamodel.Metamodel, stepConditional bool,
) []string {
	var errs []string
	if _, ok := entDef.Properties[f.Property]; !ok {
		errs = append(errs, fmt.Sprintf(
			"form %q: %sfield[%d] property %q not in metamodel for entity %q",
			formID, ctx, i, f.Property, entityType))
	}
	errs = append(errs, deprecatedSelectWidget(formID, ctx, i, f)...)
	if len(f.Transitions) > 0 {
		if propDef, hasProp := entDef.Properties[f.Property]; hasProp {
			errs = append(errs, validateTransitions(formID, i, f, propDef, meta)...)
		}
	}
	// clear_when_hidden is allowlist-validated: a typo must not silently
	// resolve to a destructive default. Note YAML `no`/`yes` decode to the
	// literal strings "no"/"yes" here (the field is typed string, and yaml.v3
	// uses the YAML 1.2 core schema), so they land in the allowlist as
	// written; `off`/`false` do not and are rejected.
	if f.ClearWhenHidden != "" && !ValidClearWhenHidden[f.ClearWhenHidden] {
		errs = append(errs, fmt.Sprintf(
			"form %q: %sfield[%d] property %q has invalid clear_when_hidden %q (valid: %s)",
			formID, ctx, i, f.Property, f.ClearWhenHidden,
			strings.Join(slices.Sorted(maps.Keys(ValidClearWhenHidden)), ", ")))
	}
	// A field can be hidden by its own `visible_when` OR by its enclosing
	// wizard step's. With neither, `clear_when_hidden` could never fire — that
	// is an author mistake worth reporting rather than a silently inert key.
	if f.ClearWhenHidden != "" && f.VisibleWhen == "" && !stepConditional {
		errs = append(errs, fmt.Sprintf(
			"form %q: %sfield[%d] property %q sets clear_when_hidden but neither it nor its step has a visible_when (it would never apply)",
			formID, ctx, i, f.Property))
	}
	// keep_on_add_another carries a value the USER entered across a
	// "Create & add another" reset. A hidden field has no user-entered value —
	// it never renders (FormFieldList.vue gates on `!field.hidden`) and is
	// excluded from the editable property set — so the key can express nothing
	// its `default` doesn't already say. Same class of inert-key mistake as
	// clear_when_hidden with nothing that can hide it.
	//
	// This is the ONLY coherence check on the key. `mode: edit` looks like a
	// second one and is not: Mode is unvalidated, has no Go consumer, and
	// getEditFormId treats it as "prefer this form when editing" with a
	// fallback to any form for the type — so a `mode: edit` form is still
	// reachable as a create form, and rejecting the key there would refuse a
	// working config. A wrong rejection breaks an operator; an inert key
	// merely does nothing.
	if f.KeepOnAddAnother && f.Hidden {
		errs = append(errs, fmt.Sprintf(
			"form %q: %sfield[%d] property %q sets keep_on_add_another on a hidden field (it has no entered value to keep; use default instead)",
			formID, ctx, i, f.Property))
	}
	errs = append(errs, validateSpan(f.Span, fmt.Sprintf("form %q: %sfield[%d]", formID, ctx, i))...)
	return errs
}

// validateFormRelation checks one form relation against the metamodel. ctx is
// an optional location prefix (see validateFormField).
func validateFormRelation(
	formID, ctx string, i int, r FormRelation, entityType string, meta *metamodel.Metamodel,
) []string {
	var errs []string

	// A span on a relation is a config mistake, not a layout instruction:
	// RelationCards / RelationPicker never read it, so it would be silently
	// discarded. Saying so beats leaving the author to conclude the feature
	// is broken. See FormRelation.Span.
	if r.Span != 0 {
		errs = append(errs, fmt.Sprintf(
			"form %q: %srelation[%d] cannot have a span (relation widgets always take the full row)",
			formID, ctx, i))
	}

	relDef, ok := meta.GetRelationDef(r.Relation)
	switch {
	case ok:
		// An absent `direction:` is inferred from the metamodel when the form's
		// entity type sits on exactly one side. When it sits on BOTH (a
		// self-referencing relation like `depends-on`), outgoing and incoming
		// are both meaningful and mean opposite things, so the author must say
		// which — there is no safe default to fall back on.
		_, res := InferDirection(entityType, r.Relation, meta)
		ambiguous := r.Direction == "" && res == DirectionAmbiguous
		if ambiguous {
			errs = append(errs, AmbiguousDirectionError(
				fmt.Sprintf("form %q: %srelation[%d]", formID, ctx, i), entityType, r.Relation))
		}
		// Canonical name resolved — check that the form's entity type is on
		// the correct side of the edge for the chosen direction. Wrong-side
		// configs are silently broken otherwise: the widget searches the wrong
		// target type and never shows existing edges. Skipped when ambiguous:
		// without a direction there is no side to check against, and the error
		// above is the actionable one.
		if !ambiguous {
			errs = append(errs, validateFormRelationSide(formID, i, entityType, r, relDef, meta)...)
		}
	default:
		if canonical, isInverse := meta.InverseOwner(r.Relation); isInverse {
			errs = append(errs, fmt.Sprintf(
				"form %q: %srelation[%d] uses inverse name %q; use `relation: %s` with `direction: incoming` to bind the inverse of %q",
				formID, ctx, i, r.Relation, canonical, canonical))
		} else {
			errs = append(errs, fmt.Sprintf(
				"form %q: %srelation[%d] references unknown relation %q",
				formID, ctx, i, r.Relation))
		}
	}

	if !validRelationDirections[r.Direction] {
		errs = append(errs, fmt.Sprintf(
			"form %q: %srelation[%d] has invalid direction %q (valid: outgoing, incoming)",
			formID, ctx, i, r.Direction))
	}

	if !validRelationWidgets[r.Widget] {
		errs = append(errs, fmt.Sprintf(
			"form %q: %srelation[%d] has invalid widget %q (valid: select, multi-select, cards)",
			formID, ctx, i, r.Widget))
	}

	return errs
}

// validateFormRelationSide checks that the form's entity type sits on
// the side of the relation that matches the chosen direction. An
// outgoing relation must be authored from a `From:` type; an incoming
// one must be authored from a `To:` type.
//
// The direction it checks against comes from InferDirection — the single
// shared rule — so an absent key resolves the same way here as it does in the
// server's config handler and the migration. Do not re-derive the side test
// locally: a second copy that drifts silently binds the wrong side, which is
// the exact bug class this file exists to prevent.
//
// When the author wrote an explicit direction and picked the wrong one, the
// message hints at flipping it. (For an ABSENT direction no hint is possible:
// inference already resolved it to whichever side the entity type is on, so a
// wrong-side error there means the type is on neither side and flipping would
// not help.)
func validateFormRelationSide(
	formID string, i int, entityType string, r FormRelation, relDef *metamodel.RelationDef, meta *metamodel.Metamodel,
) []string {
	if entityType == "" {
		return nil
	}
	dir := r.Direction
	if dir == "" {
		dir, _ = InferDirection(entityType, r.Relation, meta)
	}
	expected, opposite := relDef.From, relDef.To
	expectedSide, oppositeSide := "from", "to"
	flipDir := DirectionIncoming
	if dir.IsIncoming() {
		expected, opposite = relDef.To, relDef.From
		expectedSide, oppositeSide = "to", "from"
		flipDir = DirectionOutgoing
	}
	if slices.Contains(expected, entityType) {
		return nil
	}
	hint := ""
	if r.Direction != "" && slices.Contains(opposite, entityType) {
		hint = fmt.Sprintf(" (set `direction: %s` to bind the %s side of %q)", flipDir, oppositeSide, r.Relation)
	}
	return []string{fmt.Sprintf(
		"form %q: relation[%d] entity type %q is not a %s of relation %q (valid: %s)%s",
		formID, i, entityType, expectedSide, r.Relation, strings.Join(expected, ", "), hint)}
}

// validateTransitions checks that transition values are valid for the property's type.
func validateTransitions(
	formID string, fieldIdx int, field FormField, propDef metamodel.PropertyDef, meta *metamodel.Metamodel,
) []string {
	var errs []string

	// Get valid values for this property type
	validValues := GetValidEnumValues(propDef, meta)
	if len(validValues) == 0 {
		return errs // not an enum type, skip validation
	}

	validSet := make(map[string]bool)
	for _, v := range validValues {
		validSet[v] = true
	}

	// Check all transition keys and values
	for fromState, toStates := range field.Transitions {
		if !validSet[fromState] {
			errs = append(errs, fmt.Sprintf(
				"form %q: field[%d] transitions has invalid from-state %q",
				formID, fieldIdx, fromState))
		}
		for _, toState := range toStates {
			if !validSet[toState] {
				errs = append(errs, fmt.Sprintf(
					"form %q: field[%d] transitions has invalid to-state %q",
					formID, fieldIdx, toState))
			}
		}
	}

	return errs
}

// GetValidEnumValues returns the valid values for an enum or custom type property.
func GetValidEnumValues(propDef metamodel.PropertyDef, meta *metamodel.Metamodel) []string {
	if propDef.Type == metamodel.PropertyTypeEnum {
		return propDef.Values
	}
	// Check if it's a custom type
	if customType, ok := meta.Types[propDef.Type]; ok {
		return customType.Values
	}
	return nil
}

// validateEntityDuplicate validates one entity type's `duplicate:` block.
//
// Every named property must exist on the type, and an explicitly empty list is
// refused: absence is how a type opts out of narrowing, so an empty list would
// be a second spelling of the default — or, read the other way, a request to
// carry nothing, which the Duplicate affordance has no use for.
//
// Nil block: accepted, returns nil — absence means "carry everything visible".
func validateEntityDuplicate(
	meta *metamodel.Metamodel, entityType string, dup *DuplicateConfig,
) []string {
	if dup == nil {
		return nil
	}
	entDef, ok := meta.GetEntityDef(entityType)
	if !ok {
		// The unknown-type error is already reported by the caller; adding a
		// second error for the same cause would just be noise.
		return nil
	}
	if dup.Properties != nil && len(dup.Properties) == 0 {
		return []string{fmt.Sprintf(
			"entity_views[%q]: duplicate.properties is empty "+
				"(omit the duplicate block to carry every property)", entityType)}
	}
	var errs []string
	for _, prop := range dup.Properties {
		if _, ok := entDef.Properties[prop]; !ok {
			errs = append(errs, fmt.Sprintf(
				"entity_views[%q]: duplicate.properties names unknown property %q "+
					"for entity type %q", entityType, prop, entityType))
		}
	}
	return errs
}

// validateEntityViews validates entity_views entries: each key must be a known
// entity type, and each detail_view must reference an existing view.
func validateEntityViews(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string
	for entityType, ev := range cfg.EntityViews {
		if _, ok := meta.GetEntityDef(entityType); !ok {
			errs = append(errs, fmt.Sprintf(
				"entity_views: unknown entity type %q", entityType))
		}
		errs = append(errs, validateEntityDuplicate(meta, entityType, ev.Duplicate)...)
		errs = append(errs, validateChangeLog(entityType, ev.ChangeLog)...)

		// An entry carrying only `duplicate:` (TKT-Z8K2FS) or only
		// `mentioned_by_panel:` (TKT-HF0D5W) is legitimate, so the
		// empty-detail_view refusal applies only when nothing else is
		// declared — otherwise the error's own advice ("omit the entry") would
		// tell an operator to delete config that is doing something.
		if ev.DetailView == "" {
			if ev.Duplicate == nil && ev.MentionedByPanel == nil && !ev.MentionedByHideID && ev.ChangeLog == nil {
				errs = append(errs, fmt.Sprintf(
					"entity_views[%q]: entry declares nothing (omit the entry instead)", entityType))
			}
			continue
		}
		if _, ok := cfg.Views[ev.DetailView]; ok {
			continue
		}
		if suggestion := suggestView(ev.DetailView, cfg); suggestion != "" {
			errs = append(errs, fmt.Sprintf(
				"entity_views[%q]: references unknown view %q in detail_view (did you mean %q?)",
				entityType, ev.DetailView, suggestion))
		} else {
			errs = append(errs, fmt.Sprintf(
				"entity_views[%q]: references unknown view %q in detail_view",
				entityType, ev.DetailView))
		}
	}
	return errs
}

// validateExportRenderShape validates an `export_render:` script path's shape.
// Shape only — whether the file exists on disk is checked at app construction,
// which is where the project root is known (see httpapi.NewApp).
//
// Shared by the list and view overrides so the two cannot fail differently:
// before this, a typo'd list path failed here while the identical typo on a
// view fell through to a generic loader error at boot. kind/id name the owner
// for the message ("list"/"view").
func validateExportRenderShape(kind, id, path string) []string {
	if path == "" {
		return nil
	}
	var errs []string
	if !strings.HasSuffix(path, ".lua") {
		errs = append(errs, fmt.Sprintf(
			"%s %q: export_render must be a .lua script path, got %q", kind, id, path))
	}
	if !filepath.IsLocal(path) {
		errs = append(errs, fmt.Sprintf(
			"%s %q: export_render must be a local path under scripts/, got %q", kind, id, path))
	}
	return errs
}

// validateLists validates list definitions.
//
//nolint:gocognit // linear validation dispatcher: one independent config-vs-metamodel check per branch; splitting would scatter the rule set without lowering real complexity.
func validateLists(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for listID, list := range cfg.Lists {
		if list.IsMultiType() {
			errs = append(errs, validateMultiTypeList(listID, list, cfg, meta)...)
			continue
		}
		entDef, ok := meta.GetEntityDef(list.EntityType)
		if !ok {
			errs = append(errs, fmt.Sprintf("list %q: unknown entity type %q", listID, list.EntityType))
			continue
		}

		errs = append(errs, validateExportRenderShape("list", listID, list.ExportRender)...)

		// A typo here would silently open the create form in the list's own
		// world — the exact behavior the key exists to override, and
		// indistinguishable from never having set it. Same reasoning as
		// app.default_world (validateApp).
		//
		// Only the NAME is checked. Whether the target world resolves a face
		// for this type is deliberately NOT validated: linking to another
		// world always works, and a create writes the DEFAULT face regardless
		// (§9.4), so there is no combination to reject. The real gate is ACL —
		// the button renders only if the principal may read the target world,
		// which is per-principal and therefore not a load-time question.
		if msg := checkDeclaredWorld(fmt.Sprintf("list %q", listID), "create_world", list.CreateWorld, meta); msg != "" {
			errs = append(errs, msg)
		}

		// Validate columns
		busyColumns := 0
		for i, c := range list.Columns {
			errs = append(errs, refuseColumnRender(fmt.Sprintf("list %q: column[%d]", listID, i), c)...)
			errs = append(errs, checkListToggleColumn(listID, i, c, entDef, meta)...)
			if c.Busy != "" {
				errs = append(errs, checkListBusyColumn(listID, i, c, busyColumns > 0)...)
				busyColumns++
				continue
			}
			if c.Face {
				if c.Property != "" || c.Relation != "" {
					errs = append(errs, fmt.Sprintf(
						"list %q: column[%d] sets face together with property or relation; a face column takes neither",
						listID, i))
				}
				if len(entDef.Faces) == 0 {
					errs = append(errs, fmt.Sprintf(
						"list %q: column[%d] is a face column, but entity %q declares no faces",
						listID, i, list.EntityType))
				}
				continue
			}
			if c.Relation != "" {
				if _, ok := meta.GetRelationDef(c.Relation); !ok {
					errs = append(errs, fmt.Sprintf(
						"list %q: column[%d] references unknown relation %q",
						listID, i, c.Relation))
				}
				errs = append(errs, CheckAmbiguousDirection(
					fmt.Sprintf("list %q: column[%d]", listID, i),
					list.EntityType, c.Relation, c.Direction, meta)...)
			} else if c.Property != "" {
				if _, ok := entDef.Properties[c.Property]; !ok {
					errs = append(errs, fmt.Sprintf(
						"list %q: column[%d] property %q not in metamodel for entity %q",
						listID, i, c.Property, list.EntityType))
				}
			}
		}

		errs = append(errs, validateSortSpecs(fmt.Sprintf("list %q", listID), entDef, list.Sort)...)

		// Validate filters
		for i, f := range list.Filters {
			if !validFilterOperators[f.Operator] {
				errs = append(errs, fmt.Sprintf(
					"list %q: filter[%d] has invalid operator %q (valid: %s)",
					listID, i, f.Operator, joinMapKeys(validFilterOperators)))
			}
			if f.HasProperty() && entity.IsEntityPropertyKey(f.Property) {
				errs = append(errs, filterPropertyProblem(entDef, fmt.Sprintf("list %q: filter[%d]", listID, i), f.Property)...)
			}
		}

		// Validate filter_controls
		for i, fc := range list.FilterControls {
			if fc.Property == "" && fc.Relation == "" {
				errs = append(errs, fmt.Sprintf(
					"list %q: filter_controls[%d] must specify either property or relation",
					listID, i))
			}
			if fc.Property != "" {
				if _, ok := entDef.Properties[fc.Property]; !ok {
					errs = append(errs, fmt.Sprintf(
						"list %q: filter_controls[%d] references unknown property %q",
						listID, i, fc.Property))
				}
			}
			if fc.Relation != "" {
				if _, ok := meta.GetRelationDef(fc.Relation); !ok {
					errs = append(errs, fmt.Sprintf(
						"list %q: filter_controls[%d] references unknown relation %q",
						listID, i, fc.Relation))
				}
				errs = append(errs, CheckAmbiguousDirection(
					fmt.Sprintf("list %q: filter_controls[%d]", listID, i),
					list.EntityType, fc.Relation, fc.Direction, meta)...)
			}
		}
	}

	return errs
}

// CollectConfigWarnings returns non-fatal configuration issues that should be
// surfaced at load time (logged) but must NOT abort startup — unlike
// ValidateConfig, whose findings are hard errors. Kept as a pure,
// deterministically-ordered []string so the caller can log each and tests can
// assert on the set.
//
// It flags two conditions, over the filter controls of every list and kanban
// (both feed the shared list pipeline):
//
//   - A relation FilterControl declared `direction: incoming` whose screen's
//     entity_type is not a `to:` side of the relation. Such a filter follows
//     incoming edges into a type that is never the target, so it can only ever
//     match zero rows — a config smell, but not fatal (the filter still
//     behaves, it just filters everything out).
//   - Two screens of the same entity type configuring the same relation filter
//     with conflicting directions. The shared list pipeline is keyed by entity
//     type (not screen ID), so RelationFilterDirection resolves a single winner
//     (lists before kanbans, then lowest ID); the loser's declared direction is
//     silently ignored, which the author should know about (RR-9MJRJG).
func CollectConfigWarnings(cfg *Config, meta *metamodel.Metamodel) []string {
	var warnings []string
	for _, src := range cfg.filterControlSources() {
		for i, fc := range src.Controls {
			if fc.Relation == "" || !fc.Direction.IsIncoming() {
				continue
			}
			relDef, ok := meta.GetRelationDef(fc.Relation)
			if !ok {
				continue // unknown relation already caught as a hard error
			}
			if slices.Contains(relDef.To, src.EntityType) {
				continue
			}
			warnings = append(warnings, fmt.Sprintf(
				"%s %q: filter_controls[%d] relation %q with direction: incoming targets entity type %q, "+
					"which is not a `to:` side of the relation (valid: %s); this filter will match no rows",
				src.Kind, src.ID, i, fc.Relation, src.EntityType, strings.Join(relDef.To, ", ")))
		}
	}
	warnings = append(warnings, conflictingRelationDirectionWarnings(cfg)...)
	warnings = append(warnings, relationPropertyNameCollisionWarnings(cfg, meta)...)
	warnings = append(warnings, viewCommandPermissionWarnings(cfg)...)
	warnings = append(warnings, inertSectionRenderWarnings(cfg)...)
	warnings = append(warnings, inertWidgetWarnings(cfg, meta)...)
	warnings = append(warnings, pilesSetWarnings(cfg, meta)...)
	return append(warnings, uiSectionWarnings(cfg)...)
}

// inertSectionRenderWarnings flags `render:` on a section whose display mode
// does not render fields at all (`table` uses `columns:`; `content` renders the
// body) — the key is silently inert there (RR-675AA0). Warn rather than error,
// for the same reason as viewCommandPermissionWarnings: the config is not
// wrong, and switching a section's display mode should not be a hard failure.
func inertSectionRenderWarnings(cfg *Config) []string {
	var warnings []string
	viewIDs := make([]string, 0, len(cfg.Views))
	for id := range cfg.Views {
		viewIDs = append(viewIDs, id)
	}
	slices.Sort(viewIDs)
	for _, viewID := range viewIDs {
		for i, s := range cfg.Views[viewID].Sections {
			if sectionDisplayModesRenderingFields[s.Display] {
				continue
			}
			// Name the precise origin — section-level, or the first offending
			// field index — so the operator isn't left scanning a long
			// `fields:` list. Matches the precision validateSectionRender's
			// errors already set.
			origin := ""
			if s.Render != "" {
				origin = fmt.Sprintf("section[%d]", i)
			} else {
				for j, f := range s.Fields {
					if f.Render != "" {
						origin = fmt.Sprintf("section[%d] field[%d]", i, j)
						break
					}
				}
			}
			if origin == "" {
				continue
			}
			warnings = append(warnings, fmt.Sprintf(
				"view %q: %s sets render: on display mode %q, which does not render fields; "+
					"the setting has no effect (it applies to: %s)",
				viewID, origin, s.Display, joinMapKeys(sectionDisplayModesRenderingFields)))
		}
	}
	return warnings
}

// inertWidgetWarnings flags a `widget:` override that cannot take effect
// (TKT-3R7RF3). Two inert cases, both warned rather than errored for the same
// reason as inertSectionRenderWarnings — the config is not wrong, just
// ineffective, and a display-mode switch should not be a hard load failure:
//
//   - a display mode that renders no fields at all (`table`, `content`), the
//     exact case sectionDisplayModesRenderingFields already describes;
//   - a property the metamodel does not declare. Such a field renders through
//     the SPA's routing-hint path, which resolves a widget from the value's
//     shape and takes no override name (RR-2GBB0V). Note this is NOT because
//     the field is read-only — an unschema'd field IS editable, since a
//     missing ACL verdict reads as writable. It is because there is no
//     PropertyDef to type-check the override against, so honoring it would
//     push an unvalidated widget into a live edit control.
//
// A third inert case is deliberately NOT warned: a state-machine field on
// `render: input`, where the SPA's StatusControl owns the field and ignores
// the widget. Machine-ness is a runtime, per-entity, per-principal fact
// (computeTransitions, gated on a TransitionResolver the config layer cannot
// see), so the warning is unbuildable here rather than merely unwritten
// (RR-66MT0D). It is documented in docs/data-entry.md instead. That same field
// on `render: display` DOES honor the widget, so the interaction is two-axis.
func inertWidgetWarnings(cfg *Config, meta *metamodel.Metamodel) []string {
	var warnings []string
	viewIDs := make([]string, 0, len(cfg.Views))
	for id := range cfg.Views {
		viewIDs = append(viewIDs, id)
	}
	slices.Sort(viewIDs)
	for _, viewID := range viewIDs {
		view := cfg.Views[viewID]
		collections := viewCollectionTypes(view, meta)
		for i, s := range view.Sections {
			renders := sectionDisplayModesRenderingFields[s.Display]
			eDef, sourceType := widgetSectionDef(s, collections, meta)
			for j, f := range s.Fields {
				if f.Widget == "" {
					continue
				}
				if !renders {
					warnings = append(warnings, fmt.Sprintf(
						"view %q: section[%d] field[%d] sets widget: on display mode %q, "+
							"which does not render fields; the setting has no effect "+
							"(it applies to: %s)",
						viewID, i, j, s.Display,
						joinMapKeys(sectionDisplayModesRenderingFields)))
					continue
				}
				if eDef == nil {
					// A collection whose target type cannot be determined
					// statically (a relation with several `to:` types) is
					// legal config — ValidateConfig does NOT error on it — so
					// unlike an unknown collection this case has no other
					// signal at all. The override is accepted unvalidated and
					// works or not depending on the runtime entity type.
					if ambiguousWidgetSource(s, collections) {
						warnings = append(warnings, fmt.Sprintf(
							"view %q: section[%d] field[%d] sets widget %q, but collection %q "+
								"resolves to several entity types, so the widget cannot be "+
								"checked against the property's type at load",
							viewID, i, j, f.Widget, s.Source))
					}
					continue
				}
				if _, ok := eDef.Properties[f.Property]; !ok {
					warnings = append(warnings, fmt.Sprintf(
						"view %q: section[%d] field[%d] sets widget %q on property %q, "+
							"which type %q does not declare; the override is ignored "+
							"(a widget can only be applied to a declared property)",
						viewID, i, j, f.Widget, f.Property, sourceType))
				}
			}
		}
	}
	return warnings
}

// widgetSectionDef resolves the entity def whose properties a section's fields
// name, or nil when the source does not resolve.
//
// Three distinct situations return nil, and they are NOT equivalent:
//   - no source at all — nothing to resolve;
//   - an unknown collection — ValidateConfig already errors, so staying
//     silent here avoids a duplicate report;
//   - a known collection with no statically-determinable type (a relation with
//     several `to:` types) — legal config that ValidateConfig does NOT error
//     on, so it is the one case with no other signal. ambiguousWidgetSource
//     distinguishes it and inertWidgetWarnings reports it.
func widgetSectionDef(
	s ViewSection, collections map[string]string, meta *metamodel.Metamodel,
) (def *metamodel.EntityDef, entityType string) {
	if meta == nil || s.Source == "" {
		return nil, ""
	}
	sourceType, ok := collections[s.Source]
	if !ok || sourceType == "" {
		return nil, ""
	}
	d, ok := meta.GetEntityDef(sourceType)
	if !ok {
		return nil, ""
	}
	return d, sourceType
}

// viewCollectionTypes builds the collection-name → entity-type map a view's
// `traverse:` block defines, plus the implicit "entry" collection.
//
// ValidateConfig builds the same map inline while also reporting errors, and
// an earlier version of this function was a hand-copy of that loop — which
// promptly diverged by omitting "entry", silently skipping every
// `source: entry` section. Prefer this one function; if ValidateConfig's
// building half is ever factored out, delete this and call that instead.
//
// A traversal whose relation type is unknown, or whose target cannot be
// determined statically (several `to:` types), yields an empty target type.
// Callers must treat empty as unresolvable rather than as an error — see
// ambiguousWidgetSource.
func viewCollectionTypes(view ViewConfig, meta *metamodel.Metamodel) map[string]string {
	out := make(map[string]string, len(view.Traverse)+1)
	if view.Entry.Type != "" {
		out["entry"] = view.Entry.Type
	}
	for _, t := range view.Traverse {
		if t.CollectAs == "" {
			continue
		}
		// Match ValidateConfig's precedence exactly: it assigns Follow then
		// overwrites with FollowIncoming, so the incoming name wins when an
		// author sets both (itself a separate error).
		relName := t.Follow
		if t.FollowIncoming != "" {
			relName = t.FollowIncoming
		}
		out[t.CollectAs] = determineTargetType(t, relName, meta)
	}
	return out
}

// ambiguousWidgetSource reports whether a section names a collection that
// EXISTS but whose entity type is not statically determinable. Distinguishes
// that from an unknown collection (already a hard error) and from a section
// with no source at all.
func ambiguousWidgetSource(s ViewSection, collections map[string]string) bool {
	if s.Source == "" {
		return false
	}
	t, ok := collections[s.Source]
	return ok && t == ""
}

// viewCommandPermissionWarnings flags `permission:` on a `context: view`
// command. The key is not honored for view commands — they are denied outright
// under any configured acl.yaml (TKT-MJ02AO) — so an author who sets it would
// otherwise believe they had granted access that silently does not apply.
// Warn rather than error: the config is not wrong, it is inert, and erroring
// would break projects that pre-emptively annotate their view commands.
func viewCommandPermissionWarnings(cfg *Config) []string {
	var warnings []string
	ids := make([]string, 0, len(cfg.Commands))
	for id := range cfg.Commands {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		cmd := cfg.Commands[id]
		if cmd.Context == "view" && cmd.Permission != "" {
			warnings = append(warnings, fmt.Sprintf(
				"command %q: permission %q is ignored for context: view — view commands are denied "+
					"under any configured acl.yaml and cannot yet be granted per-command",
				id, cmd.Permission))
		}
	}
	return warnings
}

// relationPropertyNameCollisionWarnings flags a relation FilterControl (on a
// list or kanban) whose name also names a property of the screen's entity
// type, with no property FilterControl to disambiguate. Properties (per-type)
// and relations (global) are disjoint namespaces, so nothing forbids the
// collision; the runtime resolves it in favor of the PROPERTY (safe,
// backward-compatible), which means the relation filter the author configured
// silently does nothing. Warn so the ambiguity is visible at load (RR-0HWAS0).
func relationPropertyNameCollisionWarnings(cfg *Config, meta *metamodel.Metamodel) []string {
	var warnings []string
	for _, src := range cfg.filterControlSources() {
		entDef, ok := meta.GetEntityDef(src.EntityType)
		if !ok {
			continue
		}
		for i, fc := range src.Controls {
			if fc.Relation == "" {
				continue
			}
			if _, isProp := entDef.Properties[fc.Relation]; !isProp {
				continue
			}
			if cfg.HasPropertyFilterControl(src.EntityType, fc.Relation) {
				continue // an explicit property control resolves the routing
			}
			warnings = append(warnings, fmt.Sprintf(
				"%s %q: filter_controls[%d] relation %q collides with a property of entity type %q; "+
					"the filter will match the PROPERTY, not the relation — rename or add a property "+
					"filter control to disambiguate",
				src.Kind, src.ID, i, fc.Relation, src.EntityType))
		}
	}
	return warnings
}

// conflictingRelationDirectionWarnings flags (entityType, relation) pairs where
// two or more screens (lists and kanbans) of the same type configure the same
// relation filter with conflicting directions. RelationFilterDirection
// resolves to the first in filterControlSources order (lists before kanbans,
// then lowest ID), so any other screen's declared direction is ignored at
// runtime.
func conflictingRelationDirectionWarnings(cfg *Config) []string {
	// Group the screens declaring a given (entityType, relation), in
	// filterControlSources order so the winner and the warning text are
	// deterministic.
	type decl struct {
		kind      string
		id        string
		direction Direction
	}
	byPair := map[string][]decl{}
	var pairOrder []string
	for _, src := range cfg.filterControlSources() {
		for _, fc := range src.Controls {
			if fc.Relation == "" {
				continue
			}
			dir := DirectionOutgoing
			if fc.Direction.IsIncoming() {
				dir = DirectionIncoming
			}
			key := src.EntityType + "\x00" + fc.Relation
			if _, seen := byPair[key]; !seen {
				pairOrder = append(pairOrder, key)
			}
			byPair[key] = append(byPair[key], decl{kind: src.Kind, id: src.ID, direction: dir})
		}
	}

	var warnings []string
	for _, key := range pairOrder {
		decls := byPair[key]
		conflict := false
		for _, d := range decls[1:] {
			if d.direction != decls[0].direction {
				conflict = true
				break
			}
		}
		if !conflict {
			continue
		}
		parts := strings.SplitN(key, "\x00", 2)
		entityType, relation := parts[0], parts[1]
		winner := decls[0]
		var others []string
		for _, d := range decls[1:] {
			others = append(others, fmt.Sprintf("%s %s=%s", d.kind, d.id, d.direction))
		}
		warnings = append(warnings, fmt.Sprintf(
			"entity type %q: relation %q filter is configured with conflicting directions "+
				"across lists and kanbans; %s %q (direction: %s) wins (lists before kanbans, "+
				"then lowest ID), ignoring %s",
			entityType, relation, winner.kind, winner.id, winner.direction, strings.Join(others, ", ")))
	}
	return warnings
}

// sortedListIDs returns the config's list IDs in deterministic order so
// warning output is stable across runs.
func sortedListIDs(cfg *Config) []string {
	ids := make([]string, 0, len(cfg.Lists))
	for id := range cfg.Lists {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// validateViews validates view definitions with their traversal rules and sections.
//
//nolint:gocognit,gocyclo,funlen // linear validation dispatcher: one independent config-vs-metamodel check per branch; splitting would scatter the rule set without lowering real complexity.
func validateViews(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	// At most one view may target a given entity type. The detail screen
	// looks up views by entity type, so duplicates would be ambiguous.
	byType := map[string][]string{}
	for viewID, view := range cfg.Views {
		if view.Entry.Type == "" {
			continue
		}
		byType[view.Entry.Type] = append(byType[view.Entry.Type], viewID)
	}
	for entityType, viewIDs := range byType {
		if len(viewIDs) <= 1 {
			continue
		}
		slices.Sort(viewIDs)
		errs = append(errs, fmt.Sprintf(
			"multiple views target entity type %q: %s — at most one view per entity type is allowed",
			entityType, strings.Join(viewIDs, ", ")))
	}

	for viewID, view := range cfg.Views {
		// Before the entry-type check, which continues on failure: a bad
		// export_render path is worth reporting even on a view whose entry
		// type is also wrong.
		errs = append(errs, validateExportRenderShape("view", viewID, view.ExportRender)...)

		// Validate entry type
		entDef, ok := meta.GetEntityDef(view.Entry.Type)
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"view %q: entry type %q not in metamodel",
				viewID, view.Entry.Type))
			continue
		}

		// Build collection map: tracks what collections are available at each point
		// Start with "entry" which refers to the entry entity type
		collections := map[string]string{
			"entry": view.Entry.Type, // collection name -> entity type
		}

		// Validate traverse rules and track collections
		for i, t := range view.Traverse {
			// Validate from
			if t.From != "*" {
				if _, ok := collections[t.From]; !ok {
					validCollections := slices.Sorted(maps.Keys(collections))
					validCollections = append(validCollections, "*")
					errs = append(errs, fmt.Sprintf(
						"view %q: traverse[%d] references unknown collection %q in from (valid: %s)",
						viewID, i, t.From, strings.Join(validCollections, ", ")))
				}
			}

			if t.MentionedBy {
				errs = append(errs, validateMentionsStep(viewID, i, t, view)...)
				if t.CollectAs != "" {
					collections[t.CollectAs] = "" // any type can mention the entry
				}
				continue
			}

			// Validate follow/follow_incoming relation
			var relType string
			if t.Follow != "" {
				relType = t.Follow
				if _, ok := meta.GetRelationDef(t.Follow); !ok {
					if suggestion := suggestRelation(t.Follow, meta); suggestion != "" {
						errs = append(errs, fmt.Sprintf(
							"view %q: traverse[%d] references unknown relation %q in follow (did you mean %q?)",
							viewID, i, t.Follow, suggestion))
					} else {
						errs = append(errs, fmt.Sprintf(
							"view %q: traverse[%d] references unknown relation %q in follow",
							viewID, i, t.Follow))
					}
				}
			}
			if t.FollowIncoming != "" {
				relType = t.FollowIncoming
				if _, ok := meta.GetRelationDef(t.FollowIncoming); !ok {
					if suggestion := suggestRelation(t.FollowIncoming, meta); suggestion != "" {
						errs = append(errs, fmt.Sprintf(
							"view %q: traverse[%d] references unknown relation %q in follow_incoming (did you mean %q?)",
							viewID, i, t.FollowIncoming, suggestion))
					} else {
						errs = append(errs, fmt.Sprintf(
							"view %q: traverse[%d] references unknown relation %q in follow_incoming",
							viewID, i, t.FollowIncoming))
					}
				}
			}
			if t.Follow == "" && t.FollowIncoming == "" {
				errs = append(errs, fmt.Sprintf(
					"view %q: traverse[%d] must specify either follow or follow_incoming",
					viewID, i))
			}
			if t.Follow != "" && t.FollowIncoming != "" {
				errs = append(errs, fmt.Sprintf(
					"view %q: traverse[%d] cannot specify both follow and follow_incoming",
					viewID, i))
			}
			errs = append(errs, validateTraverseWhere(fmt.Sprintf("view %q: traverse[%d]", viewID, i), t)...)

			// Validate collect_as is specified
			if t.CollectAs == "" {
				errs = append(errs, fmt.Sprintf(
					"view %q: traverse[%d] must specify collect_as",
					viewID, i))
			} else {
				// Determine target entity type for this collection
				targetType := determineTargetType(t, relType, meta)
				collections[t.CollectAs] = targetType
			}
		}

		errs = append(errs, validateMentionsUsed(viewID, view)...)

		// Validate sections
		for i, s := range view.Sections {
			// Validate source
			sourceType := ""
			if s.Source != "" {
				if entityType, ok := collections[s.Source]; ok {
					sourceType = entityType
				} else {
					validSources := slices.Sorted(maps.Keys(collections))
					errs = append(errs, fmt.Sprintf(
						"view %q: section[%d] references unknown collection %q in source (valid: %s)",
						viewID, i, s.Source, strings.Join(validSources, ", ")))
				}
			}

			// Validate display mode
			if !validSectionDisplayModes[s.Display] {
				errs = append(errs, fmt.Sprintf(
					"view %q: section[%d] has invalid display mode %q (valid: %s)",
					viewID, i, s.Display, joinMapKeys(validSectionDisplayModes)))
			}

			errs = append(errs, validateNestedSection(viewID, i, s, view, collections, meta)...)
			errs = append(errs, validateSectionByType(viewID, i, s, view, meta)...)

			// Outside the source-resolution guard below for the same reason
			// render/widget are: an opted-in section with a bad `create:` is
			// wrong regardless of whether its source collection resolves.
			errs = append(errs, validateSectionCreate(viewID, i, s, view, cfg, meta)...)
			errs = append(errs, validateSectionHideEmpty(viewID, i, s)...)
			errs = append(errs, validateSectionHideEmptyFields(viewID, i, s)...)
			errs = append(errs, validateSectionHideIdentity(viewID, i, s)...)

			// Spans are checked unconditionally — deliberately NOT inside the
			// `sourceType != ""` guard below, which only runs when the source
			// collection resolves. A bad span is wrong regardless of whether
			// the section's source is valid, and hiding it behind an unrelated
			// error would surface it only after the first one was fixed.
			for j, f := range s.Fields {
				errs = append(errs, validateSpan(f.Span,
					fmt.Sprintf("view %q: section[%d] field[%d]", viewID, i, j))...)
			}

			// Validate render modes (TKT-HOIX1). Deliberately OUTSIDE the
			// source-resolution guards below: `render` is a closed enum needing
			// no metamodel knowledge, so a section whose source doesn't resolve
			// must still have it checked (RR-4ICH8M). The per-field loops below
			// also never see the section-level value.
			errs = append(errs, validateSectionRender(viewID, i, s)...)
			// Busy columns are list-only (TKT-TU3XH4). Outside the source
			// guards for the same reason as render: no metamodel is needed.
			errs = append(errs, refuseSectionBusyColumns(viewID, i, s)...)
			// Editable columns and totals (TKT-4Q2EIVZ) need at most the
			// entry type, which is known whatever the source resolves to.
			errs = append(errs, validateSectionColumnRender(viewID, i, s)...)
			if sourceType == "" {
				errs = append(errs, checkMixedTablePaths(meta, viewID, view, i, s)...)
			}
			errs = append(errs, validateSectionInputColumnTypes(viewID, i, s, view, meta)...)
			errs = append(errs, validateSectionTotals(viewID, i, s, view.Entry.Type, meta)...)

			// Relation fields (TKT-CADCFX) need only the entry type, which is
			// known whatever the section's source resolves to.
			errs = append(errs, validateSectionRelationFields(viewID, i, s, view.Entry.Type, meta)...)

			// Validate widget overrides (TKT-3R7RF3), outside the guard for the
			// same reason: an unregistered widget name is checkable without the
			// metamodel. The type-compatibility half needs the entity def, so
			// it is passed when resolvable and skipped (never failed) when not.
			var widgetDef *metamodel.EntityDef
			if sourceType != "" {
				if d, ok := meta.GetEntityDef(sourceType); ok {
					widgetDef = d
				}
			}
			errs = append(errs, validateSectionFieldWidget(viewID, i, s, widgetDef, meta)...)

			// Validate fields (if source type is known)
			if sourceType != "" { //nolint:nestif // nested guards each check a distinct optional field of the source config.
				if sourceDef, ok := meta.GetEntityDef(sourceType); ok {
					for j, f := range s.Fields {
						if f.Property != "" && f.Property != "title" && f.Property != "id" {
							if _, ok := sourceDef.Properties[f.Property]; !ok {
								errs = append(errs, fmt.Sprintf(
									"view %q: section[%d] field[%d] property %q not in entity %q",
									viewID, i, j, f.Property, sourceType))
							}
						}
					}

					// Validate columns. A nested section uses
					// parent_columns/child_columns instead; see
					// validateNestedSection.
					for j, c := range s.Columns {
						if strings.Contains(c.Property, ".") {
							if err := checkTablePath(meta, sourceType, s, c); err != nil {
								errs = append(errs, fmt.Sprintf("view %q: section[%d] column[%d]: %v", viewID, i, j, err))
							}
						} else if c.Property != "" && c.Property != "title" && c.Property != "id" {
							if _, ok := sourceDef.Properties[c.Property]; !ok {
								errs = append(errs, fmt.Sprintf(
									"view %q: section[%d] column[%d] property %q not in entity %q",
									viewID, i, j, c.Property, sourceType))
							}
						}
						if c.Relation != "" {
							if _, ok := meta.GetRelationDef(c.Relation); !ok {
								errs = append(errs, fmt.Sprintf(
									"view %q: section[%d] column[%d] references unknown relation %q",
									viewID, i, j, c.Relation))
							}
						}
					}

					// Validate group_by
					if s.GroupBy != "" {
						if _, ok := sourceDef.Properties[s.GroupBy]; !ok {
							errs = append(errs, fmt.Sprintf(
								"view %q: section[%d] group_by references unknown property %q",
								viewID, i, s.GroupBy))
						}
					}
				}
			} else if s.Source == "entry" {
				// Source is entry, use entry entity def
				for j, f := range s.Fields {
					if f.Property != "" && f.Property != "title" && f.Property != "id" {
						if _, ok := entDef.Properties[f.Property]; !ok {
							errs = append(errs, fmt.Sprintf(
								"view %q: section[%d] field[%d] property %q not in entity %q",
								viewID, i, j, f.Property, view.Entry.Type))
						}
					}
				}
			}
		}
	}

	return errs
}

// collectionTypes returns every entity type a collection may hold.
//
// [determineTargetType] answers with ONE type and yields "" for a relation
// declaring several `to:` types — correct for its callers, which need a single
// type or nothing. A nested section needs the whole set instead: a relation
// reaching both `task` and `bug` is ordinary (15 of the 47 relations in rela's
// own schema declare more than one `to:` type), and each type may declare its
// own columns.
//
// Returns nil for the implicit `entry` collection, whose type comes from the
// view rather than a rule, and for a name no rule collects.
func collectionTypes(view ViewConfig, name string, meta *metamodel.Metamodel) []string {
	if name == "entry" {
		if view.Entry.Type != "" {
			return []string{view.Entry.Type}
		}
		return nil
	}
	// Later rules win, matching the executor: a second rule with the same
	// collect_as merges into the same bucket.
	var rule *ViewTraverse
	for i := range view.Traverse {
		if view.Traverse[i].CollectAs == name {
			rule = &view.Traverse[i]
		}
	}
	if rule == nil {
		return nil
	}
	return TraverseTargetTypes(*rule, meta)
}

// validateLevelColumns checks one level's per-type column map for a nested
// section: every key must be a type the level can actually hold, and every
// column must name a property of the type it is declared for.
//
// A type the level CAN hold but that the map omits is not an error — it
// renders title and id only, the same "absent means default" rule
// [Gantt.Sources] uses, so adding a type to a relation never breaks a view.
// validateSectionSort checks a section's sort keys against the entity types
// the level can hold.
//
// A property is accepted when SOME allowed type declares it, not every one: a
// level reached through a multi-target relation legitimately mixes types, and
// a row whose type lacks the property simply sorts as absent (last ascending),
// which is the same answer the store gives. Requiring every type to declare it
// would refuse a reasonable config.
//
// When allowed is empty the type is not statically known — determineTargetType
// returns "" for a multi-`to:` relation — so only the shape is checked. That
// matches how `columns:` handles the same case: validate where the type is
// known, skip where it is not, rather than guessing.
//
// "id" is always valid: every entity has one, and it is the universal sort
// tiebreak.
//
// "modified" is refused EXPLICITLY. A section renders from a traversal result,
// where modification time is not carried, so a section sorted on it would
// silently not sort. It would also be refused as a side effect of the
// declared-by check below — no entity type declares a property with that name
// — but only until someone declares one, and a guard that holds by accident
// is not a guard.
func validateSectionSort(
	viewID string, i int, key string, specs []SortSpec,
	allowed []string, meta *metamodel.Metamodel,
) []string {
	var errs []string
	for n, spec := range specs {
		switch {
		case spec.Property == "":
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] %s[%d] has no property", viewID, i, key, n))
			continue
		case spec.Direction != "" && spec.Direction != "asc" && spec.Direction != "desc":
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] %s[%d] has invalid direction %q (use \"asc\" or \"desc\")",
				viewID, i, key, n, spec.Direction))
		}
		if spec.Property == "modified" {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] %s[%d] sorts on %q, which a section cannot order by "+
					"(a traversal result carries no modification time)",
				viewID, i, key, n, spec.Property))
			continue
		}
		if spec.Property == "id" || len(allowed) == 0 {
			continue
		}
		declaredBy := make([]string, 0, len(allowed))
		for _, entityType := range allowed {
			if def, ok := meta.GetEntityDef(entityType); ok {
				if _, has := def.Properties[spec.Property]; has {
					declaredBy = append(declaredBy, entityType)
				}
			}
		}
		if len(declaredBy) == 0 {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] %s[%d] sorts on %q, which no type at this level declares (types: %s)",
				viewID, i, key, n, spec.Property, strings.Join(allowed, ", ")))
		}
	}
	return errs
}

func validateLevelColumns(
	viewID string, i int, level string, byType map[string][]ListColumn,
	allowed []string, meta *metamodel.Metamodel,
) []string {
	var errs []string
	allowedSet := make(map[string]bool, len(allowed))
	for _, t := range allowed {
		allowedSet[t] = true
	}
	for _, entityType := range slices.Sorted(maps.Keys(byType)) {
		if len(allowed) > 0 && !allowedSet[entityType] {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] %s declares columns for %q, which this level never holds (valid: %s)",
				viewID, i, level, entityType, strings.Join(allowed, ", ")))
			continue
		}
		entDef, ok := meta.GetEntityDef(entityType)
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] %s references unknown entity type %q",
				viewID, i, level, entityType))
			continue
		}
		for j, c := range byType[entityType] {
			if c.Property != "" && c.Property != "title" && c.Property != "id" {
				if _, ok := entDef.Properties[c.Property]; !ok {
					errs = append(errs, fmt.Sprintf(
						"view %q: section[%d] %s[%q] column[%d] property %q not in entity %q",
						viewID, i, level, entityType, j, c.Property, entityType))
				}
			}
			if c.Relation != "" {
				if _, ok := meta.GetRelationDef(c.Relation); !ok {
					errs = append(errs, fmt.Sprintf(
						"view %q: section[%d] %s[%q] column[%d] references unknown relation %q",
						viewID, i, level, entityType, j, c.Relation))
				}
			}
		}
	}
	return errs
}

// nestedOnlyKeyErr reports a nested-only key authored on another display mode.
func nestedOnlyKeyErr(viewID string, i int, key, display string) string {
	return fmt.Sprintf(
		"view %q: section[%d] sets %s but display is %q (it requires display: %s)",
		viewID, i, key, display, DisplayNested)
}

// validateNestedSection checks the `children:` key that `display: nested`
// requires, and refuses the two shapes that would render a silently wrong
// section rather than failing.
//
// collections is the accumulated collection→entity-type map the surrounding
// loop already built for `source:`, so a `children:` typo is reported against
// the same vocabulary and cannot drift from it.
//
// The two refusals, both of which would otherwise produce a section that looks
// fine and is not:
//
//   - `children:` naming a bucket NOT collected by a rule that walked FROM
//     `source:`. Nesting comes from the traverse shape, so an unrelated bucket
//     yields rows with no children at all — an empty tree, not an error.
//   - `recursive: true` on the rule that collected the children. The recursive
//     walk reports ids level by level without retaining which node each came
//     from (see viewResult.Parents in internal/httpapi), so the section would
//     render flat with every child under no parent.
func validateNestedSection(
	viewID string, i int, s ViewSection, view ViewConfig, collections map[string]string,
	meta *metamodel.Metamodel,
) []string {
	if s.Display != DisplayNested {
		var errs []string
		if s.Children != "" {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] sets children %q but display is %q (children requires display: %s)",
				viewID, i, s.Children, s.Display, DisplayNested))
		}
		if s.ParentColumns != nil {
			errs = append(errs, nestedOnlyKeyErr(viewID, i, "parent_columns", s.Display))
		}
		if s.ChildColumns != nil {
			errs = append(errs, nestedOnlyKeyErr(viewID, i, "child_columns", s.Display))
		}
		if s.ParentSort != nil {
			errs = append(errs, nestedOnlyKeyErr(viewID, i, "parent_sort", s.Display))
		}
		if s.ChildSort != nil {
			errs = append(errs, nestedOnlyKeyErr(viewID, i, "child_sort", s.Display))
		}
		errs = append(errs, validateSectionSort(viewID, i, "sort", s.Sort,
			collectionTypes(view, s.Source, meta), meta)...)
		return errs
	}

	// A nested section is per-level and per-type, so the flat list `table`
	// uses cannot apply to it — refuse rather than silently ignore.
	if len(s.Columns) > 0 {
		return []string{fmt.Sprintf(
			"view %q: section[%d] has display: %s, which takes parent_columns/child_columns "+
				"(keyed by entity type) instead of columns",
			viewID, i, DisplayNested)}
	}

	if s.Children == "" {
		return []string{fmt.Sprintf(
			"view %q: section[%d] has display: %s but no children (name the collection to nest under each row)",
			viewID, i, DisplayNested)}
	}
	if s.Children == s.Source {
		return []string{fmt.Sprintf(
			"view %q: section[%d] nests collection %q under itself (children must differ from source)",
			viewID, i, s.Children)}
	}
	if _, ok := collections[s.Children]; !ok {
		return []string{fmt.Sprintf(
			"view %q: section[%d] references unknown collection %q in children (valid: %s)",
			viewID, i, s.Children, strings.Join(slices.Sorted(maps.Keys(collections)), ", "))}
	}

	// Find the rule that collected the children and check it nests under the
	// section's own source. Later rules win, matching the executor, where a
	// second rule with the same collect_as merges into the same bucket.
	var child *ViewTraverse
	for j := range view.Traverse {
		if view.Traverse[j].CollectAs == s.Children {
			child = &view.Traverse[j]
		}
	}
	if child == nil {
		// Reachable only for `entry`, which every view seeds without a rule.
		return []string{fmt.Sprintf(
			"view %q: section[%d] cannot nest collection %q (no traverse rule collects it)",
			viewID, i, s.Children)}
	}
	var errs []string
	if child.From != s.Source {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] nests %q under %q, but the rule collecting %q traverses from %q "+
				"(the children rule must start from the section's source)",
			viewID, i, s.Children, s.Source, s.Children, child.From))
	}
	if child.MentionedBy {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] nests %q, which a mentioned_by step collects; "+
				"backlinks carry no parent to nest under",
			viewID, i, s.Children))
	}
	if child.Recursive {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] nests %q, which is collected recursively; "+
				"display: %s renders exactly two levels and cannot attribute a recursive walk",
			viewID, i, s.Children, DisplayNested))
	}
	if len(s.Sort) > 0 {
		errs = append(errs, fmt.Sprintf(
			"view %q: section[%d] has display: %s, which takes parent_sort/child_sort "+
				"(one per level) instead of sort",
			viewID, i, DisplayNested))
	}
	errs = append(errs, validateLevelColumns(viewID, i, "parent_columns", s.ParentColumns,
		collectionTypes(view, s.Source, meta), meta)...)
	errs = append(errs, validateLevelColumns(viewID, i, "child_columns", s.ChildColumns,
		collectionTypes(view, s.Children, meta), meta)...)
	errs = append(errs, validateSectionSort(viewID, i, "parent_sort", s.ParentSort,
		collectionTypes(view, s.Source, meta), meta)...)
	errs = append(errs, validateSectionSort(viewID, i, "child_sort", s.ChildSort,
		collectionTypes(view, s.Children, meta), meta)...)
	return errs
}

// determineTargetType determines the entity type that a traverse rule collects.
func determineTargetType(t ViewTraverse, relType string, meta *metamodel.Metamodel) string {
	if relType == "" {
		return ""
	}
	relDef, ok := meta.GetRelationDef(relType)
	if !ok {
		return ""
	}

	// For outgoing (follow), target is relation's To types
	// For incoming (follow_incoming), target is relation's From types
	if t.Follow != "" {
		if len(relDef.To) == 1 {
			return relDef.To[0]
		}

		return "" // multiple possible types, can't determine statically
	}
	if t.FollowIncoming != "" {
		if len(relDef.From) == 1 {
			return relDef.From[0]
		}

		return "" // multiple possible types
	}

	return ""
}

// suggestRelation finds a similar relation name for typo suggestions.
func suggestRelation(name string, meta *metamodel.Metamodel) string {
	nameLower := strings.ToLower(name)
	for relName := range meta.Relations {
		if strings.EqualFold(relName, name) {
			return relName
		}
		// Simple similarity: check if one contains the other
		relNameLower := strings.ToLower(relName)
		if strings.Contains(relNameLower, nameLower) || strings.Contains(nameLower, relNameLower) {
			return relName
		}
	}

	return ""
}

// validateKanbanColumnProperty checks that column_property is an enum of the
// card type and that explicit columns name its values.
func validateKanbanColumnProperty(
	kanbanID string, kanban Kanban, entDef *metamodel.EntityDef, meta *metamodel.Metamodel,
) []string {
	propDef, ok := entDef.Properties[kanban.ColumnProperty]
	if !ok {
		return []string{fmt.Sprintf("kanban %q: column_property %q not in entity %q",
			kanbanID, kanban.ColumnProperty, kanban.EntityType)}
	}
	validValues := GetValidEnumValues(propDef, meta)
	if len(validValues) == 0 {
		return []string{fmt.Sprintf("kanban %q: column_property %q must be an enum type",
			kanbanID, kanban.ColumnProperty)}
	}
	var errs []string
	for i, col := range kanban.Columns {
		if !slices.Contains(validValues, col.Value) {
			errs = append(errs, fmt.Sprintf(
				"kanban %q: columns[%d] value %q is not valid for %q (valid: %s)",
				kanbanID, i, col.Value, kanban.ColumnProperty, strings.Join(validValues, ", ")))
		}
	}
	return errs
}

// validateKanbanLayout checks the layout and card style values, and what a
// wall cannot be combined with.
func validateKanbanLayout(kanbanID string, kanban Kanban) []string {
	var errs []string
	switch kanban.Layout {
	case "", LayoutWall:
	default:
		errs = append(errs, fmt.Sprintf("kanban %q: layout %q is not valid (valid: %s)", kanbanID, kanban.Layout, LayoutWall))
	}
	switch kanban.Card.Style {
	case "", CardStyleNote:
	default:
		errs = append(errs, fmt.Sprintf(
			"kanban %q: card.style %q is not valid (valid: %s)", kanbanID, kanban.Card.Style, CardStyleNote))
	}
	if kanban.Layout == LayoutWall && kanban.SwimlaneProperty != "" {
		errs = append(errs, fmt.Sprintf("kanban %q: swimlanes are not supported with layout: wall", kanbanID))
	}
	// A plain wall has no columns; a list of them would be silently ignored.
	if kanban.Layout == LayoutWall && kanban.ColumnProperty == "" && kanban.ColumnsFrom == nil && len(kanban.Columns) > 0 {
		errs = append(errs, fmt.Sprintf("kanban %q: columns need column_property", kanbanID))
	}
	return errs
}

// validateKanbanColumnsFrom checks a relation-backed board (TKT-KJ3Q07).
func validateKanbanColumnsFrom(kanbanID string, kanban Kanban, meta *metamodel.Metamodel) []string {
	var errs []string
	cf := kanban.ColumnsFrom
	if kanban.ColumnProperty != "" {
		errs = append(errs, fmt.Sprintf("kanban %q: column_property and columns_from are mutually exclusive", kanbanID))
	}
	if len(kanban.Columns) > 0 {
		errs = append(errs, fmt.Sprintf("kanban %q: columns cannot be combined with columns_from", kanbanID))
	}
	if kanban.SwimlaneProperty != "" {
		errs = append(errs, fmt.Sprintf("kanban %q: swimlanes are not supported with columns_from", kanbanID))
	}
	prefix := fmt.Sprintf("kanban %q: columns_from", kanbanID)
	return append(errs, validateRelationColumns(prefix, kanban.EntityType, relationColumnsSource{
		Relation: cf.Relation, OfferedBy: cf.OfferedBy, OrderBy: cf.OrderBy, StyleFrom: cf.StyleFrom,
	}, meta)...)
}

// relationColumnsSource is the part a kanban's `columns_from` and a list's
// relation `group_by` share.
type relationColumnsSource struct {
	Relation, OfferedBy, OrderBy, StyleFrom string
}

// validateRelationColumns checks the relation that a board's columns or a
// list's sections come from. It must be single-valued and single-target, so a
// row sits in exactly one column and the column type is known at load time.
// OfferedBy, when set, must point at that target type; OrderBy must be one of
// its properties; StyleFrom must be one of its enum properties.
func validateRelationColumns(
	prefix, entityType string, src relationColumnsSource, meta *metamodel.Metamodel,
) []string {
	relation, offeredBy, orderBy := src.Relation, src.OfferedBy, src.OrderBy
	var errs []string
	rel, ok := meta.GetRelationDef(relation)
	if !ok {
		return append(errs, fmt.Sprintf("%s: relation %q is not a relation type", prefix, relation))
	}
	if !slices.Contains(rel.From, entityType) {
		errs = append(errs, fmt.Sprintf("%s: relation %q does not start at %q", prefix, relation, entityType))
	}
	if maxOut := rel.MaxOutgoing; maxOut == nil || *maxOut != 1 {
		errs = append(errs, fmt.Sprintf("%s: relation %q must declare max_outgoing: 1", prefix, relation))
	}
	if len(rel.To) != 1 {
		return append(errs, fmt.Sprintf("%s: relation %q must have exactly one target type", prefix, relation))
	}
	target := rel.To[0]
	if offeredBy != "" {
		offered, ok := meta.GetRelationDef(offeredBy)
		switch {
		case !ok:
			errs = append(errs, fmt.Sprintf("%s: offered_by %q is not a relation type", prefix, offeredBy))
		case !slices.Contains(offered.To, target):
			errs = append(errs, fmt.Sprintf("%s: offered_by %q does not point to %q", prefix, offeredBy, target))
		}
	}
	if orderBy != "" {
		if targetDef, ok := meta.GetEntityDef(target); ok {
			if _, has := targetDef.Properties[orderBy]; !has {
				errs = append(errs, fmt.Sprintf("%s: order_by %q is not a property of %q", prefix, orderBy, target))
			}
		}
	}
	if src.StyleFrom != "" {
		errs = append(errs, validateStyleFrom(prefix, src.StyleFrom, rel.To, meta)...)
	}
	return errs
}

// validateKanbans validates kanban board definitions.
//
//nolint:gocognit,gocyclo,funlen // linear validation dispatcher: one independent config-vs-metamodel check per branch; splitting would scatter the rule set without lowering real complexity.
func validateKanbans(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for kanbanID, kanban := range cfg.Kanbans {
		// Validate entity type
		entDef, ok := meta.GetEntityDef(kanban.EntityType)
		if !ok {
			errs = append(errs, fmt.Sprintf("kanban %q: unknown entity type %q", kanbanID, kanban.EntityType))
			continue
		}

		errs = append(errs, validateKanbanLayout(kanbanID, kanban)...)
		errs = append(errs, validateKanbanActions(kanbanID, kanban, cfg)...)

		// Columns come from a relation or from an enum column_property. A
		// wall may have neither: it is then one grid of all cards.
		switch {
		case kanban.ColumnsFrom != nil:
			errs = append(errs, validateKanbanColumnsFrom(kanbanID, kanban, meta)...)
		case kanban.ColumnProperty == "" && kanban.Layout == LayoutWall:
		case kanban.ColumnProperty == "":
			errs = append(errs, fmt.Sprintf("kanban %q: column_property is required", kanbanID))
		default:
			errs = append(errs, validateKanbanColumnProperty(kanbanID, kanban, entDef, meta)...)
		}

		// Icon names are checked unconditionally — deliberately NOT inside the
		// enum guards above, which only run when column_property resolves to an
		// enum. A bad icon name is wrong regardless, and burying it behind an
		// unrelated error would surface it only after the first one was fixed.
		for i, col := range kanban.Columns {
			errs = append(errs, validateIconName(col.Icon,
				fmt.Sprintf("kanban %q: columns[%d]", kanbanID, i))...)
		}
		for i, lane := range kanban.Swimlanes {
			errs = append(errs, validateIconName(lane.Icon,
				fmt.Sprintf("kanban %q: swimlanes[%d]", kanbanID, i))...)
		}

		// Validate swimlane_property if specified
		if kanban.SwimlaneProperty != "" { //nolint:nestif // nested guards each check a distinct optional field of the kanban config.
			propDef, ok := entDef.Properties[kanban.SwimlaneProperty]
			if !ok {
				errs = append(errs, fmt.Sprintf(
					"kanban %q: swimlane_property %q not in entity %q",
					kanbanID, kanban.SwimlaneProperty, kanban.EntityType))
			} else {
				// Check if it's an enum type
				validValues := GetValidEnumValues(propDef, meta)
				if len(validValues) == 0 {
					errs = append(errs, fmt.Sprintf(
						"kanban %q: swimlane_property %q must be an enum type",
						kanbanID, kanban.SwimlaneProperty))
				} else {
					// Validate swimlane values if specified
					validSet := make(map[string]bool)
					for _, v := range validValues {
						validSet[v] = true
					}
					for i, lane := range kanban.Swimlanes {
						if !validSet[lane.Value] {
							errs = append(errs, fmt.Sprintf(
								"kanban %q: swimlanes[%d] value %q is not valid for %q (valid: %s)",
								kanbanID, i, lane.Value, kanban.SwimlaneProperty, strings.Join(validValues, ", ")))
						}
					}
				}
			}
		}

		// Validate card title property
		if kanban.Card.Title != "" {
			if _, ok := entDef.Properties[kanban.Card.Title]; !ok {
				errs = append(errs, fmt.Sprintf(
					"kanban %q: card.title property %q not in entity %q",
					kanbanID, kanban.Card.Title, kanban.EntityType))
			}
		}

		// Validate card fields
		busySeen := false
		for i, f := range kanban.Card.Fields {
			errs = append(errs, checkCardFieldCounts(kanbanID, i, f, kanban.EntityType, meta)...)
			if f.Busy != "" {
				if busySeen {
					errs = append(errs, fmt.Sprintf(
						"kanban %q: card.fields[%d]: a card has at most one busy field", kanbanID, i))
				}
				busySeen = true
				continue
			}
			if f.Comments {
				continue
			}
			if f.Relation != "" {
				if _, ok := meta.GetRelationDef(f.Relation); !ok {
					errs = append(errs, fmt.Sprintf(
						"kanban %q: card.fields[%d] references unknown relation %q",
						kanbanID, i, f.Relation))
				}
				at := fmt.Sprintf("kanban %q: card.fields[%d]", kanbanID, i)
				errs = append(errs, CheckAmbiguousDirection(at, kanban.EntityType, f.Relation, f.Direction, meta)...)
				errs = append(errs, checkCardFieldRelatedProperty(at, f, kanban.EntityType, meta)...)
				continue
			}
			if f.Property != "" && f.Property != "title" && f.Property != "id" {
				if _, ok := entDef.Properties[f.Property]; !ok {
					errs = append(errs, fmt.Sprintf(
						"kanban %q: card.fields[%d] property %q not in entity %q",
						kanbanID, i, f.Property, kanban.EntityType))
				}
			}
		}

		errs = append(errs, validateKanbanColumnSummary(kanbanID, kanban, entDef)...)
		errs = append(errs, validateKanbanCellColors(kanbanID, kanban, entDef, meta, cfg)...)
		errs = append(errs, validateKanbanQuickAdd(kanbanID, kanban, entDef, meta)...)
		errs = append(errs, validateKanbanAddColumn(kanbanID, kanban, entDef)...)

		errs = append(errs, rollupMisuse(fmt.Sprintf("kanban %q", kanbanID), entDef,
			kanban.Filters, kanban.FilterControls)...)
		for _, kp := range [][2]string{
			{"column_property", kanban.ColumnProperty}, {"swimlane_property", kanban.SwimlaneProperty},
		} {
			if isRollup(entDef, kp[1]) {
				errs = append(errs, fmt.Sprintf("kanban %q: %s %q is a roll-up; a board cannot "+
					"group on a value computed when a card is read", kanbanID, kp[0], kp[1]))
			}
		}

		// Validate filter properties
		for i, f := range kanban.Filters {
			if !validFilterOperators[f.Operator] {
				errs = append(errs, fmt.Sprintf(
					"kanban %q: filters[%d] has invalid operator %q (valid: %s)",
					kanbanID, i, f.Operator, joinMapKeys(validFilterOperators)))
			}
			if f.HasProperty() && entity.IsEntityPropertyKey(f.Property) {
				errs = append(errs, filterPropertyProblem(entDef, fmt.Sprintf("kanban %q: filters[%d]", kanbanID, i), f.Property)...)
			}
		}

		// Validate filter_controls
		for i, fc := range kanban.FilterControls {
			if fc.Property == "" && fc.Relation == "" {
				errs = append(errs, fmt.Sprintf(
					"kanban %q: filter_controls[%d] must specify either property or relation",
					kanbanID, i))
			}
			if fc.Property != "" {
				if _, ok := entDef.Properties[fc.Property]; !ok {
					errs = append(errs, fmt.Sprintf(
						"kanban %q: filter_controls[%d] references unknown property %q",
						kanbanID, i, fc.Property))
				}
			}
			if fc.Relation != "" {
				if _, ok := meta.GetRelationDef(fc.Relation); !ok {
					errs = append(errs, fmt.Sprintf(
						"kanban %q: filter_controls[%d] references unknown relation %q",
						kanbanID, i, fc.Relation))
				}
				errs = append(errs, CheckAmbiguousDirection(
					fmt.Sprintf("kanban %q: filter_controls[%d]", kanbanID, i),
					kanban.EntityType, fc.Relation, fc.Direction, meta)...)
			}
		}

		// Validate form references
		if kanban.EditForm != "" {
			if _, ok := cfg.Forms[kanban.EditForm]; !ok {
				errs = append(errs, fmt.Sprintf(
					"kanban %q: references unknown form %q in edit_form",
					kanbanID, kanban.EditForm))
			}
		}
		if kanban.CreateForm != "" {
			if _, ok := cfg.Forms[kanban.CreateForm]; !ok {
				errs = append(errs, fmt.Sprintf(
					"kanban %q: references unknown form %q in create_form",
					kanbanID, kanban.CreateForm))
			}
		}
	}

	return errs
}

// validateDashboard validates the default dashboard and every named one.
// An error names the dashboard: `dashboard:` for the default one,
// `dashboards[<name>]:` for a named one.
func validateDashboard(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for _, name := range slices.Sorted(maps.Keys(cfg.Dashboards)) {
		switch {
		case name == DefaultDashboardName:
			errs = append(errs, fmt.Sprintf(
				"dashboards: the name %q is reserved for the default dashboard; "+
					"configure it under the top-level dashboard: key instead", name))
		case !urlSegmentPattern.MatchString(name):
			errs = append(errs, fmt.Sprintf(
				"dashboards: name %q is invalid (lowercase letter first, then up to 31 of a-z, 0-9, _ or -)",
				name))
		}
	}

	for _, d := range cfg.AllDashboards() {
		prefix := "dashboard"
		if d.Name != "" {
			prefix = fmt.Sprintf("dashboards[%s]", d.Name)
		}
		errs = append(errs, validateDashboardCards(prefix, d.Config.Cards)...)
		for i, card := range d.Config.Cards {
			errs = append(errs, validateDashboardCardSource(cfg, meta, prefix, i, card)...)
		}
		errs = append(errs, validateEntityDashboard(cfg, meta, prefix, d)...)
		errs = append(errs, validateDashboardValidation(prefix, d.Config)...)
	}

	return errs
}

// validateEntityDashboard checks entity_type on a dashboard and the scope of
// its cards. An entity dashboard is only under `dashboards:`, and every card
// is a `list:` card scoped by a relation from the anchor type to the list's
// type: a query card runs through search in the SPA, where nothing narrows it
// to the anchor, and an unscoped card would count the whole type under one
// entity's title. A plain dashboard has no anchor, so its cards take no
// scope.
func validateEntityDashboard(cfg *Config, meta *metamodel.Metamodel, prefix string, d NamedDashboard) []string {
	anchorType := d.Config.EntityType
	if anchorType == "" {
		var errs []string
		for i, card := range d.Config.Cards {
			if card.Scope != nil {
				errs = append(errs, fmt.Sprintf("%s: card[%d] %q: scope needs entity_type on the dashboard "+
					"(only an entity dashboard has an anchor)", prefix, i, card.Title))
			}
		}
		return errs
	}
	if d.Name == "" {
		return []string{prefix + ": entity_type is only allowed on a dashboard under dashboards: " +
			"(the default dashboard has no entity to count for)"}
	}
	if meta != nil {
		if _, ok := meta.GetEntityDef(anchorType); !ok {
			return []string{fmt.Sprintf("%s: unknown entity_type %q", prefix, anchorType)}
		}
	}
	var errs []string
	for i, card := range d.Config.Cards {
		at := fmt.Sprintf("%s: card[%d] %q", prefix, i, card.Title)
		switch sc := card.Scope; {
		case card.List == "":
			errs = append(errs, at+": a card of an entity dashboard needs list: "+
				"(a query: card cannot be narrowed to the anchor)")
		case sc == nil:
			errs = append(errs, at+": scope is required on an entity dashboard (set scope: {relation, direction})")
		case sc.Root:
			errs = append(errs, at+": scope: root is not allowed on a card (a card needs a relation)")
		case !sc.NarrowsToAnchor():
			errs = append(errs, at+": scope.relation or scope.along is required")
		case cfg.IsMultiTypeList(card.List) && sc.IsWalk():
			errs = append(errs, at+": scope.along needs a list of one entity type")
		case cfg.IsMultiTypeList(card.List):
		default:
			rowType := cfg.Lists[card.List].EntityType
			errs = append(errs, checkAnchorScope(meta, at, anchorType, rowType, *sc)...)
		}
	}
	return errs
}

// validateDashboardCards validates the cards of one dashboard. prefix names
// the dashboard in each message.
func validateDashboardCards(prefix string, cards []DashboardCard) []string {
	var errs []string
	for i, card := range cards {
		// Validate display mode
		if !validDashboardDisplayModes[card.Display] {
			errs = append(errs, fmt.Sprintf(
				"%s: card[%d] %q has invalid display mode %q (valid: %s)",
				prefix, i, card.Title, card.Display, joinMapKeys(validDashboardDisplayModes)))
		}
		errs = append(errs, validateDashboardCardWidth(prefix, i, card)...)
		if card.HideEmpty && (card.Records != nil || card.Display == DisplayLine) {
			errs = append(errs, fmt.Sprintf("%s: card[%d] %q sets hide_empty, which a line card does not take: it has no rows",
				prefix, i, card.Title))
		}
		// Busy columns are list-only (TKT-TU3XH4). Every card is checked
		// here, whatever its source or display.
		for j, c := range card.Columns {
			errs = append(errs, refuseListOnlyColumn(fmt.Sprintf("%s: card[%d] %q column[%d]", prefix, i, card.Title, j), c)...)
			errs = append(errs, refuseColumnRender(fmt.Sprintf("%s: card[%d] %q column[%d]", prefix, i, card.Title, j), c)...)
		}

		// Validate sort directions
		for j, s := range card.Sort {
			if !validSortDirections[s.Direction] {
				errs = append(errs, fmt.Sprintf(
					"%s: card[%d] %q sort[%d] has invalid direction %q (valid: asc, desc)",
					prefix, i, card.Title, j, s.Direction))
			}
		}

		// For breakdown display, group_by should be specified
		if card.Display == "breakdown" && card.GroupBy == "" {
			errs = append(errs, fmt.Sprintf(
				"%s: card[%d] %q uses breakdown display but has no group_by",
				prefix, i, card.Title))
		}

		// For table display, columns should be specified
		if card.Display == "table" && len(card.Columns) == 0 {
			errs = append(errs, fmt.Sprintf(
				"%s: card[%d] %q uses table display but has no columns",
				prefix, i, card.Title))
		}
	}
	return errs
}

// appIDRegex defines the allowed format for app IDs — same shape as action IDs.
// The ID is used as the URL path segment for GET /api/v1/_apps/{id}, so it must
// be filesystem- and URL-safe.
var appIDRegex = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// ValidAppID reports whether id is a syntactically valid app ID. Apps are
// discovered by scanning apps/*.html; the id is the filename stem and is used as
// the URL path segment for GET /api/v1/_apps/{id}, so it must be filesystem- and
// URL-safe. Exported so the scanner and the request handler share one rule.
func ValidAppID(id string) bool { return appIDRegex.MatchString(id) }

// validateCommands validates command definitions.
// actionIDRegex defines the allowed format for action IDs.
// Lowercase letters, digits, hyphens, underscores, 1-64 characters.
var actionIDRegex = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// reservedListKeys are single-character keys already used by useListKeyboard.ts.
// Action key bindings must not conflict with these.
var reservedListKeys = map[string]string{
	"j": "move down", "k": "move up",
	"o": "open", "e": "edit", "n": "new",
	"h": "previous page", "l": "next page",
}

// reservedListKeyOrder is the reserved keys in the order the docs list them.
var reservedListKeyOrder = []string{"j", "k", "o", "e", "n", "h", "l"}

// actionKeyRegex allows a single lowercase letter or digit as a shortcut key.
var actionKeyRegex = regexp.MustCompile(`^[a-z0-9]$`)

// validateActionKey checks an action's optional shortcut key. A key is only
// required when a list references the action. usedBy names the lists and
// boards that offer the action, for the message.
func validateActionKey(id, key string, usedBy []string) []string {
	switch {
	case key == "":
		return nil
	case !actionKeyRegex.MatchString(key):
		return []string{fmt.Sprintf(
			"actions: %q key %q must be a single lowercase letter or digit", id, key)}
	}
	meaning, reserved := reservedListKeys[key]
	if !reserved {
		return nil
	}
	where := ""
	if len(usedBy) > 0 {
		where = " and offered by " + strings.Join(usedBy, ", ")
	}
	return []string{fmt.Sprintf(
		"actions: %q declares key %q%s, but %q is a reserved list shortcut (%s); "+
			"pick a key other than %s", id, key, where, key, meaning, strings.Join(reservedListKeyOrder, ", "))}
}

// actionUsers names the lists and boards whose `actions:` offer an action,
// sorted, for a message.
func actionUsers(cfg *Config, actionID string) []string {
	var out []string
	for id, l := range cfg.Lists {
		if slices.Contains(l.Actions, actionID) {
			out = append(out, fmt.Sprintf("list %q", id))
		}
	}
	for id, k := range cfg.Kanbans {
		if slices.Contains(k.Actions, actionID) {
			out = append(out, fmt.Sprintf("kanban %q", id))
		}
	}
	slices.Sort(out)
	return out
}

// validateActionStyle refuses a `style:` other than empty or danger.
func validateActionStyle(id string, style ActionStyle) []string {
	switch style {
	case "", ActionStyleDanger:
		return nil
	}
	return []string{fmt.Sprintf("actions: %q style %q is not known (use %q or leave it out)",
		id, style, ActionStyleDanger)}
}

// validateActions checks action definitions: ID format, set/script exclusivity,
// script path safety, and key shortcut validity.
func validateActions(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for id, action := range cfg.Actions {
		if !actionIDRegex.MatchString(id) {
			errs = append(errs, fmt.Sprintf(
				"actions: invalid action ID %q (must match ^[a-z0-9_-]{1,64}$)", id))
			continue
		}

		errs = append(errs, validateActionStyle(id, action.Style)...)

		hasScript := action.Script != ""
		hasSet := len(action.Set) > 0
		if action.Assign != "" {
			if e := assignActionModeError(id, action); e != "" {
				errs = append(errs, e)
				continue
			}
			hasSet = true // a declarative row write, like set
		}

		if action.LLM != nil {
			errs = append(errs, validateLLMAction(id, action, meta)...)
			errs = append(errs, validateActionScope(id, action, true, meta)...)
			continue
		}

		if hasScript && hasSet {
			errs = append(errs, fmt.Sprintf(
				"actions: %q has both script and set (must have one, not both)", id))
			continue
		}
		if !hasScript && !hasSet {
			errs = append(errs, fmt.Sprintf(
				"actions: %q has neither script, set nor llm (must have one)", id))
			continue
		}

		// Script validation
		if hasScript {
			if !strings.HasSuffix(action.Script, ".lua") {
				errs = append(errs, fmt.Sprintf(
					"actions: %q script %q must have .lua extension", id, action.Script))
			}
			if !filepath.IsLocal(action.Script) {
				errs = append(errs, fmt.Sprintf(
					"actions: %q script %q must be a local path (no '..' or absolute paths)",
					id, action.Script))
			}
		}

		errs = append(errs, validateActionRequest(id, action, hasScript)...)
		errs = append(errs, validateActionScope(id, action, hasScript, meta)...)
		errs = append(errs, validateActionElevation(id, action, hasScript, meta)...)

		errs = append(errs, validateActionKey(id, action.Key, actionUsers(cfg, id))...)
	}

	for _, listID := range slices.Sorted(maps.Keys(cfg.Lists)) {
		if list := cfg.Lists[listID]; !list.IsMultiType() {
			errs = append(errs, listActionRefErrors(cfg, meta, listID, list)...)
		}
	}

	for listID, list := range cfg.Lists {
		if list.IsMultiType() {
			continue
		}
		errs = append(errs, validateToolbarActions(listID, list, cfg)...)
	}

	return errs
}

// listActionRefErrors checks the actions a single-type list references:
// each exists, has a label and a unique key, and sets only properties of
// the list's type.
func listActionRefErrors(cfg *Config, meta *metamodel.Metamodel, listID string, list List) []string {
	var errs []string
	seenKeys := map[string]string{} // key → action ID
	entDef, hasEntDef := meta.GetEntityDef(list.EntityType)

	for _, actionID := range list.Actions {
		action, ok := cfg.Actions[actionID]
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"list %q: references unknown action %q", listID, actionID))
			continue
		}

		errs = append(errs, listActionKindErrors(listID, list, actionID, action)...)

		// Actions referenced by lists must have label and key
		if action.Label == "" {
			errs = append(errs, fmt.Sprintf(
				"list %q: action %q must have a label when used in a list", listID, actionID))
		}
		if action.Key == "" {
			errs = append(errs, fmt.Sprintf(
				"list %q: action %q must have a key when used in a list", listID, actionID))
		} else if prev, dup := seenKeys[action.Key]; dup {
			errs = append(errs, fmt.Sprintf(
				"list %q: actions %q and %q have duplicate key %q", listID, prev, actionID, action.Key))
		} else {
			seenKeys[action.Key] = actionID
		}

		// Validate set properties against the list's entity type
		if len(action.Set) > 0 && hasEntDef {
			for prop := range action.Set {
				if _, ok := entDef.Properties[prop]; !ok {
					errs = append(errs, fmt.Sprintf(
						"list %q: action %q sets unknown property %q for entity type %q",
						listID, actionID, prop, list.EntityType))
				}
			}
		}
	}
	return errs
}

// listActionKindErrors checks that a list may run the action at all. A batch
// llm action sends each selected row's address, and the server gates every
// row as the detail page would (TKT-I2SRNWR). Another llm action needs
// apply: auto, and any other entity-bound action is refused.
func listActionKindErrors(listID string, list List, actionID string, action Action) []string {
	switch {
	case action.LLM != nil && action.LLM.Batch != nil:
		if msg := batchActionRefError(action, list.EntityType); msg != "" {
			return []string{fmt.Sprintf("list %q: action %q %s", listID, actionID, msg)}
		}
	case action.LLM != nil:
		return listLLMActionErrors(listID, list, actionID, action)
	case action.AvailableOn != nil:
		return []string{entityBoundActionRefError(fmt.Sprintf("list %q", listID), actionID)}
	}
	return nil
}

// listLLMActionErrors checks an `llm:` action in a list's `actions:`. A
// list runs it on each selected row, which is the entity it is bound to, so
// it must run on the list's type. It must apply its own proposal: a list has
// no dialog to review one proposal per row (TKT-WQ925LL).
func listLLMActionErrors(listID string, list List, actionID string, action Action) []string {
	var errs []string
	if !action.LLM.Auto() {
		errs = append(errs, fmt.Sprintf(
			"list %q: action %q only proposes changes; a list runs an llm action only with apply: auto or batch:",
			listID, actionID))
	}
	if subject := action.Subject(); subject != list.EntityType {
		errs = append(errs, fmt.Sprintf(
			"list %q: action %q runs on %q, not on the list's type %q", listID, actionID, subject, list.EntityType))
	}
	return errs
}

// validateToolbarActions checks a list's `toolbar_actions:`. Each id must name
// an action that can run without a row: a script action (a `set:` has no
// entity to set on) that is not entity-bound, with a label for the button.
// These are the rules a navigation `action:` follows, plus the two the button
// needs to be usable.
func validateToolbarActions(listID string, list List, cfg *Config) []string {
	var errs []string
	where := fmt.Sprintf("list %q toolbar_actions", listID)
	seen := make(map[string]bool, len(list.ToolbarActions))
	for _, actionID := range list.ToolbarActions {
		if seen[actionID] {
			errs = append(errs, fmt.Sprintf("%s: action %q is listed twice", where, actionID))
			continue
		}
		seen[actionID] = true
		action, ok := cfg.Actions[actionID]
		switch {
		case !ok:
			errs = append(errs, fmt.Sprintf("%s: references unknown action %q", where, actionID))
		case action.AvailableOn != nil:
			errs = append(errs, entityBoundActionRefError(where, actionID))
		case action.Script == "":
			errs = append(errs, fmt.Sprintf(
				"%s: action %q has no script (a toolbar action runs without a selected row, "+
					"so a set: action has nothing to set)", where, actionID))
		case action.Label == "":
			errs = append(errs, fmt.Sprintf(
				"%s: action %q needs a label to show on the button", where, actionID))
		}
	}
	return errs
}

// validateKanbanActions checks a board's `actions:`: each a labeled batch
// llm action on the board's entity type, listed once.
func validateKanbanActions(kanbanID string, kanban Kanban, cfg *Config) []string {
	var errs []string
	where := fmt.Sprintf("kanban %q actions", kanbanID)
	seen := make(map[string]bool, len(kanban.Actions))
	for _, actionID := range kanban.Actions {
		if seen[actionID] {
			errs = append(errs, fmt.Sprintf("%s: action %q is listed twice", where, actionID))
			continue
		}
		seen[actionID] = true
		action, ok := cfg.Actions[actionID]
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: references unknown action %q", where, actionID))
			continue
		}
		if msg := batchActionRefError(action, kanban.EntityType); msg != "" {
			errs = append(errs, fmt.Sprintf("%s: action %q %s", where, actionID, msg))
		}
		if action.Label == "" {
			errs = append(errs, fmt.Sprintf("%s: action %q needs a label to show on the button", where, actionID))
		}
	}
	return errs
}

// validateActionScope checks the detail-page keys of one action
// (TKT-VVS16W): available_on, and when, style and order, which only mean
// something with it.
// The when expression itself is compiled by conditionlint, which knows the
// predicate language; this checks only the structure.
func validateActionScope(id string, action Action, hasScript bool, meta *metamodel.Metamodel) []string {
	var errs []string
	scope := action.AvailableOn
	if scope == nil {
		if action.When != "" {
			errs = append(errs, fmt.Sprintf(
				"actions: %q has when but no available_on (when decides which detail pages "+
					"offer the action, so it needs available_on to apply to)", id))
		}
		if action.Style != "" || action.Order != 0 {
			errs = append(errs, fmt.Sprintf(
				"actions: %q has style or order but no available_on (both only change "+
					"the buttons on a detail page, so they need available_on to apply to)", id))
		}
		return errs
	}
	if !hasScript {
		errs = append(errs, fmt.Sprintf(
			"actions: %q has available_on but no script (a detail-page action runs a script)", id))
	}
	if len(scope.EntityTypes) == 0 {
		errs = append(errs, fmt.Sprintf(
			"actions: %q available_on needs at least one entity type in entity_types", id))
	}
	for _, et := range scope.EntityTypes {
		def, ok := meta.GetEntityDef(et)
		if !ok {
			errs = append(errs, fmt.Sprintf(
				"actions: %q available_on references unknown entity type %q", id, et))
			continue
		}
		for _, face := range scope.Faces {
			if _, declared := def.Faces[face]; !declared {
				errs = append(errs, fmt.Sprintf(
					"actions: %q available_on face %q is not declared on entity type %q",
					id, face, et))
			}
		}
	}
	return errs
}

// validateActionElevation checks `allow_acl_bypass:` and `elevated_updates:`
// on one action (TKT-JA5SABG). An action is invoked by whoever may POST it,
// so the elevation it grants must be narrow and written down in full:
//
//  1. Only `write` is accepted. The handle has update_entity and nothing
//     else; read elevation on an action would publish rows past the
//     caller's ACL.
//  2. It needs a script and a permission:, so only callers the operator
//     chose can reach the elevated write.
//  3. It needs a non-empty elevated_updates: whose types and properties are
//     declared, so the scope names real fields.
//  4. elevated_updates: without allow_acl_bypass: write is refused, because
//     it would grant nothing and look as if it did.
func validateActionElevation(id string, action Action, hasScript bool, meta *metamodel.Metamodel) []string {
	if !action.AllowACLBypass.Enabled() {
		if len(action.ElevatedUpdates) > 0 {
			return []string{fmt.Sprintf(
				"actions: %q has elevated_updates but no allow_acl_bypass: %s", id, metamodel.ACLBypassWrite)}
		}
		return nil
	}
	var errs []string
	if action.AllowACLBypass != metamodel.ACLBypassWrite {
		errs = append(errs, fmt.Sprintf(
			"actions: %q: allow_acl_bypass must be %q on an action (got %q); an action may only make "+
				"the elevated updates its elevated_updates: names", id, metamodel.ACLBypassWrite, action.AllowACLBypass))
	}
	if !hasScript {
		errs = append(errs, fmt.Sprintf(
			"actions: %q: allow_acl_bypass applies only to a script action", id))
	}
	if action.Permission == "" {
		errs = append(errs, fmt.Sprintf(
			"actions: %q: permission is required when allow_acl_bypass is set; without it every "+
				"caller who may run actions gets the elevated updates", id))
	}
	if len(action.ElevatedUpdates) == 0 {
		errs = append(errs, fmt.Sprintf(
			"actions: %q: allow_acl_bypass needs elevated_updates naming the types and properties "+
				"the action may update", id))
	}
	if meta == nil {
		return errs
	}
	for _, typ := range slices.Sorted(maps.Keys(action.ElevatedUpdates)) {
		errs = append(errs, elevatedTypeErrors(id, typ, action.ElevatedUpdates[typ], meta)...)
	}
	return errs
}

// elevatedTypeErrors checks one elevated_updates entry. The key must be the
// canonical type name, because the scope is matched against the stored type.
// A faced type has no row at the implicit face, so its key must name one
// declared face as `type@face`, and a type without faces takes no face.
// A property must be one a patch can write: computed, rollup, file and
// external_ref properties are always refused at write time. A unique
// property is refused because a scoped update would let the caller probe
// for a value held by an entity they cannot see.
func elevatedTypeErrors(id, key string, props []string, meta *metamodel.Metamodel) []string {
	typ, face, faced := strings.Cut(key, entity.StateRefSeparator)
	def, ok := meta.GetEntityDef(typ)
	if !ok {
		return []string{fmt.Sprintf("actions: %q elevated_updates references unknown entity type %q", id, typ)}
	}
	if canonical := meta.ResolveAlias(typ); canonical != typ {
		return []string{fmt.Sprintf(
			"actions: %q elevated_updates uses alias %q; name the entity type %q", id, typ, canonical)}
	}
	switch {
	case !faced && len(def.Faces) > 0:
		return []string{fmt.Sprintf(
			"actions: %q elevated_updates: entity type %q has faces; name one as %q",
			id, typ, typ+entity.StateRefSeparator+"<face>")}
	case faced && len(def.Faces) == 0:
		return []string{fmt.Sprintf(
			"actions: %q elevated_updates: entity type %q has no faces; drop %q", id, typ,
			entity.StateRefSeparator+face)}
	case faced:
		if _, declared := def.Faces[face]; !declared {
			return []string{fmt.Sprintf(
				"actions: %q elevated_updates: entity type %q declares no face %q", id, typ, face)}
		}
	}
	if len(props) == 0 {
		return []string{fmt.Sprintf("actions: %q elevated_updates lists no properties for entity type %q", id, typ)}
	}
	var errs []string
	for _, p := range props {
		pd, declared := def.Properties[p]
		switch {
		case !declared:
			errs = append(errs, fmt.Sprintf(
				"actions: %q elevated_updates property %q is not declared on entity type %q", id, p, typ))
		case pd.IsDerived() ||
			pd.Type == metamodel.PropertyTypeFile || pd.Type == metamodel.PropertyTypeExternalRef:
			errs = append(errs, fmt.Sprintf(
				"actions: %q elevated_updates property %q of %q cannot be written by an update", id, p, typ))
		case pd.Unique:
			errs = append(errs, fmt.Sprintf(
				"actions: %q elevated_updates property %q of %q is unique; an elevated update may not set it",
				id, p, typ))
		}
	}
	return errs
}

// entityBoundActionRefError reports a reference to an action with
// available_on from a surface that cannot supply the entity address such an
// action requires. Without it the button would render and every click would
// fail.
func entityBoundActionRefError(where, actionID string) string {
	return fmt.Sprintf(
		"%s: references action %q, which has available_on and runs only against one entity "+
			"on its detail page; declare a separate action (it may share the script) for this surface",
		where, actionID)
}

func validateCommands(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for cmdID, cmd := range cfg.Commands {
		if cmd.Label == "" {
			errs = append(errs, fmt.Sprintf("command %q: label is required", cmdID))
		}
		if cmd.Script == "" {
			errs = append(errs, fmt.Sprintf("command %q: script is required", cmdID))
		}
		if !validCommandContexts[cmd.Context] {
			errs = append(errs, fmt.Sprintf(
				"command %q: invalid context %q (valid: %s)",
				cmdID, cmd.Context, joinMapKeys(validCommandContexts)))
		}
		if cmd.AvailableOn != nil {
			errs = append(errs, validateCommandScope(cmdID, *cmd.AvailableOn, cfg, meta)...)
		}
	}

	return errs
}

// validateCommandScope checks that every view, list, entity type and
// dashboard a command's `available_on:` names exists.
func validateCommandScope(cmdID string, scope CommandScope, cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string
	for _, v := range scope.Views {
		if _, ok := cfg.Views[v]; !ok {
			errs = append(errs, fmt.Sprintf(
				"command %q: available_on references unknown view %q", cmdID, v))
		}
	}
	for _, l := range scope.Lists {
		if _, ok := cfg.Lists[l]; !ok {
			errs = append(errs, fmt.Sprintf(
				"command %q: available_on references unknown list %q", cmdID, l))
		}
	}
	for _, et := range scope.EntityTypes {
		if _, ok := meta.GetEntityDef(et); !ok {
			errs = append(errs, fmt.Sprintf(
				"command %q: available_on references unknown entity type %q", cmdID, et))
		}
	}
	if e := dashboardRefError(scope.Dashboard, cfg); e != "" {
		errs = append(errs, fmt.Sprintf("command %q: available_on %s", cmdID, e))
	}
	return errs
}

// validateDocuments validates document configurations.
//
// validateApp validates app-level settings. PlantUMLServerURL, when set,
// must be an absolute http/https URL with a host: the SPA feeds it straight
// into an <img src>, so a malformed or non-http scheme (e.g. javascript:,
// data:, protocol-relative //host, or a bare host) is rejected at load time
// rather than reaching a user's browser. Empty is valid (PlantUML disabled).
//
// http:// is additionally restricted to loopback. The SPA encodes the diagram
// source into the URL it fetches, so a cleartext request publishes that source
// to anyone on the path — and diagram source is ordinary private content. On
// loopback there is no network segment to observe, which is why the common
// "PlantUML as a local sidecar" deployment stays valid; anywhere else, the
// operator can use TLS.
func validateApp(cfg *Config, meta *metamodel.Metamodel) []string {
	errs := validateDefaultWorldAlias(cfg.App.DefaultWorld, meta)
	errs = append(errs, validateAppLanguage(cfg.App.Language)...)
	errs = append(errs, validateAppLanguages(cfg.App.Languages, cfg.App.Language)...)
	errs = append(errs, validateAppTimeZone(cfg.App.TimeZone)...)
	errs = append(errs, validateWorldSwitcher(cfg.App.WorldSwitcher)...)
	if logo := cfg.App.Logo; logo != "" {
		if err := validAccountLink(logo); err != nil {
			errs = append(errs, fmt.Sprintf("app.logo: %q %v", logo, err))
		}
	}
	return append(errs, validatePlantUMLURL(cfg.App.PlantUMLServerURL)...)
}

// The values of app.world_switcher. Empty means WorldSwitcherHeader.
const (
	WorldSwitcherHeader = "header"
	WorldSwitcherNone   = "none"
)

// validateWorldSwitcher checks app.world_switcher. A typo would otherwise
// leave the switcher in the header and look like the setting does nothing.
func validateWorldSwitcher(v string) []string {
	switch v {
	case "", WorldSwitcherHeader, WorldSwitcherNone:
		return nil
	}
	return []string{fmt.Sprintf("app.world_switcher: must be %q or %q, got %q",
		WorldSwitcherHeader, WorldSwitcherNone, v)}
}

// SupportedUILanguages lists the base languages the web app has a message
// file for, one per frontend/src/i18n/locales/<lang>.json.
// TestSupportedUILanguagesMatchLocaleFiles keeps the two in step.
var SupportedUILanguages = []string{"en", "nl"}

// validateAppLanguages checks app.languages: each entry a supported base
// language in lower case, without a region, listed once. A default language
// outside the list would show a language the users cannot pick, so
// app.language must be one of them.
func validateAppLanguages(langs []string, def string) []string {
	if len(langs) == 0 {
		return nil
	}
	var errs []string
	seen := map[string]bool{}
	for _, l := range langs {
		switch {
		case !slices.Contains(SupportedUILanguages, l):
			errs = append(errs, fmt.Sprintf("app.languages: %q is not a supported interface language; supported: %s",
				l, strings.Join(SupportedUILanguages, ", ")))
		case seen[l]:
			errs = append(errs, fmt.Sprintf("app.languages: %q is listed twice", l))
		}
		seen[l] = true
	}
	if def != "" {
		if tag, err := language.Parse(def); err == nil {
			base, _ := tag.Base()
			if !seen[base.String()] {
				errs = append(errs, fmt.Sprintf("app.language: %q is not one of app.languages (%s)",
					def, strings.Join(langs, ", ")))
			}
		}
	}
	return errs
}

// validateAppLanguage checks app.language: a well-formed BCP 47 tag whose
// base language has a message file. A typo would otherwise fall through to
// the browser language and look like the setting does nothing.
//
// The tag must already be in canonical form apart from case, and carry no
// extension or private-use part. language.Parse is lenient where the SPA is
// not: it reads `nl_NL` as nl-NL, while the browser's Intl.getCanonicalLocales
// rejects it, so the SPA would drop the setting. An extension such as
// `-u-ca-buddhist` would change the calendar used to format every date.
// validateAppTimeZone checks app.time_zone: empty, or an IANA time zone
// name. "Local" names the server's own zone, not a place, so it fails.
func validateAppTimeZone(name string) []string {
	if name == "" {
		return nil
	}
	if _, err := time.LoadLocation(name); err != nil || name == "Local" {
		return []string{fmt.Sprintf("app.time_zone: %q is not an IANA time zone name such as Europe/Amsterdam", name)}
	}
	return nil
}

func validateAppLanguage(tag string) []string {
	if tag == "" {
		return nil
	}
	parsed, err := language.Parse(tag)
	if err != nil || !strings.EqualFold(parsed.String(), tag) {
		return []string{fmt.Sprintf("app.language: %q is not a valid BCP 47 language tag", tag)}
	}
	lower := strings.ToLower(tag)
	if len(parsed.Extensions()) > 0 || strings.HasPrefix(lower, "x-") || strings.Contains(lower, "-x-") {
		return []string{fmt.Sprintf("app.language: %q has an extension or private-use part; "+
			"use a language with an optional script and region, such as nl or nl-BE", tag)}
	}
	base, _ := parsed.Base()
	if !slices.Contains(SupportedUILanguages, base.String()) {
		return []string{fmt.Sprintf("app.language: %q has no interface translation; supported languages: %s",
			tag, strings.Join(SupportedUILanguages, ", "))}
	}
	return nil
}

// validateDefaultWorldAlias checks app.default_world, the deprecated alias of
// schema.yaml's default_world (TKT-7IZHP0 D3).
//
// The schema decides the default world: its default_world key (required
// when it declares more than one world), else its only declared world, else
// the generated "default". The alias may only
// restate that answer. A name that differs fails the load, whether it is a
// typo or a real world, because the HTTP surface and every non-HTTP reader
// would otherwise land in different worlds, and nothing would look broken.
func validateDefaultWorldAlias(w string, meta *metamodel.Metamodel) []string {
	if w == "" {
		return nil
	}
	if meta == nil {
		if w == metamodel.DefaultWorldName {
			return nil
		}
		return []string{"app.default_world: set, but no metamodel is available to validate it against"}
	}
	if err := metamodel.CheckWorldName(meta, w); err != nil {
		return []string{"app.default_world: " + err.Error()}
	}
	if eff := metamodel.EffectiveDefaultWorld(meta); w != eff {
		return []string{fmt.Sprintf(
			"app.default_world: %q contradicts the schema's default world %q; app.default_world is a "+
				"deprecated alias for default_world in schema.yaml and must match it, or be removed",
			w, eff)}
	}
	return nil
}

// validatePlantUMLURL checks app.plantuml_server_url; see validateApp.
func validatePlantUMLURL(raw string) []string {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	switch {
	case err != nil:
		return []string{fmt.Sprintf("app.plantuml_server_url: not a valid URL: %v", err)}
	case !httpscheme.IsHTTP(u.Scheme):
		return []string{fmt.Sprintf("app.plantuml_server_url: scheme must be http or https, got %q", u.Scheme)}
	case u.Host == "":
		return []string{"app.plantuml_server_url: must include a host"}
	case u.Scheme == "http" && !isLoopbackHost(u.Hostname()):
		return []string{fmt.Sprintf(
			"app.plantuml_server_url: http:// sends diagram source in cleartext; "+
				"use https:// (http is allowed only for loopback), got host %q", u.Hostname())}
	}
	return nil
}

// isLoopbackHost reports whether host (a URL's Hostname(), so already stripped
// of port, userinfo and IPv6 brackets) names the local machine.
//
// A single trailing dot is stripped first: "localhost." is the fully-qualified
// form of the same name, and refusing it would reject a legitimate local setup.
//
// The IP case is delegated to net.IP.IsLoopback, which covers all of 127.0.0.0/8
// and ::1 (in any spelling, including the IPv4-mapped ::ffff:127.0.0.1) rather
// than just the two addresses people usually write. The name case matches
// "localhost" exactly and case-insensitively: a suffix or prefix test would
// accept "localhost.evil.com" and "127.0.0.1.evil.com", which resolve wherever
// their owner points them. Any other name — including one that happens to
// resolve to 127.0.0.1 today — is treated as remote, because resolution can
// change and validation runs at config-load time.
//
// Errs toward refusing: an unusual spelling of a loopback address (the decimal
// "2130706433", say) is rejected rather than parsed, which costs an operator a
// clearer URL and never permits cleartext to a remote host.
func isLoopbackHost(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}

// ReservedExportSegment is the final path segment that turns a document URL
// into an export request (/_documents/{document}/_export), and is therefore a
// name no document may take.
//
// It is declared HERE rather than imported from httpapi because httpapi
// imports this package, so the dependency cannot run the other way. httpapi's
// exportSegment is an alias of this constant, so renaming one is a compile
// error in the other; TestExportSegmentPremise asserts the two agree.
const ReservedExportSegment = "_export"

// validateDocumentTokens refuses `capabilities.tokens` on a document. A render
// is a GET (see validateDocumentElevation), and a token refresh rotates a
// stored credential: a prefetch or a reload would spend it. Connector work
// belongs in a schedule or a background automation (TKT-01KZSO).
func validateDocumentTokens(docID string, doc DocumentConfig) []string {
	if len(doc.Capabilities.Tokens) == 0 {
		return nil
	}
	return []string{fmt.Sprintf(
		"document %q: capabilities.tokens is not supported on a document; a render is a GET. "+
			"Call the external API from a schedule or a background automation", docID)}
}

// Invariant: every document must have entity_type set, and exactly one of
// {command, script} must be non-empty. entity_type is enforced at the HTTP
// handler layer to reject cross-type render requests; the mutual exclusion
// prevents ambiguous configs (which renderer runs when both are set?).
func validateDocuments(cfg *Config) []string {
	var errs []string

	for docID, doc := range cfg.Documents {
		// entity_type is NOT required: omitting it declares a standalone
		// document (DocumentConfig.IsStandalone). What a standalone document
		// cannot have is an edit: block — that button navigates to a form for
		// the document's entity, and there is no entity. Checked here rather
		// than left to render time so the author learns at config load.
		//
		// The nil-vs-{} caveat on Edit (see its godoc) does not matter here:
		// both shapes mean "no button", and only a non-nil Edit is an error.
		if doc.IsStandalone() && doc.Edit != nil {
			errs = append(errs, fmt.Sprintf(
				"document %q: edit is not supported without entity_type (a standalone document has no entity to edit)",
				docID))
		}

		// "_export" is the reserved final segment of the document export routes
		// (/_documents/{doc}/_export), so no document may take it as a name.
		//
		// Be precise about why, because the obvious reason is wrong: such a
		// document is NOT unreachable today. The dispatch matches the reserved
		// segment only in FINAL position, so all four shapes still resolve —
		// /_documents/_export renders it, /_documents/_export/_export exports
		// it, and the anchored pair works too. The reservation is
		// forward-compatibility, not a repair: a name that is simultaneously a
		// route keyword is one dispatch change away from being shadowed
		// silently, and the failure would be a document that stops rendering
		// with no error anywhere. Refusing at load costs an operator one
		// rename and removes the whole class.
		errs = append(errs, validateDocumentTokens(docID, doc)...)

		if docID == ReservedExportSegment {
			errs = append(errs, fmt.Sprintf(
				"document %q: %q is reserved for the export route (/_documents/{document}/%s); rename the document",
				docID, ReservedExportSegment, ReservedExportSegment))
		}

		hasCmd := len(doc.Command) > 0
		hasScript := doc.Script != ""
		switch {
		case hasCmd && hasScript:
			errs = append(errs, fmt.Sprintf(
				"document %q: command and script are mutually exclusive", docID))
		case !hasCmd && !hasScript:
			errs = append(errs, fmt.Sprintf(
				"document %q: one of command or script must be set", docID))
		}

		errs = append(errs, validateDocumentElevation(docID, doc, hasScript)...)

		// {id} / {id_lower} were removed in TKT-QGHNVA: they spliced a
		// request-derived value into a shell string. Fail at config load with
		// the replacement named, rather than silently passing the literal
		// "{id}" through to the renderer — a silent pass would look like a
		// working config that produces a document about the wrong thing.
		for _, arg := range doc.Command {
			if strings.Contains(arg, "{id}") || strings.Contains(arg, "{id_lower}") {
				errs = append(errs, fmt.Sprintf(
					"document %q: {id}/{id_lower} are no longer supported; "+
						"use {in}, the entry entity's markdown file whose frontmatter carries `id:` "+
						"(commands now run without a shell, so the id never reaches the command line)",
					docID))
				break
			}
		}

		if doc.Edit != nil { //nolint:nestif // nested branches validate distinct doc.Edit sub-fields.
			if doc.Edit.Form == "" {
				errs = append(errs, fmt.Sprintf(
					"document %q: edit.form is required when edit is set", docID))
			} else if _, ok := cfg.Forms[doc.Edit.Form]; !ok {
				if suggestion := suggestForm(doc.Edit.Form, cfg); suggestion != "" {
					errs = append(errs, fmt.Sprintf(
						"document %q: edit.form references unknown form %q (did you mean %q?)",
						docID, doc.Edit.Form, suggestion))
				} else {
					errs = append(errs, fmt.Sprintf(
						"document %q: edit.form references unknown form %q",
						docID, doc.Edit.Form))
				}
			}
			if doc.Edit.Label == "" {
				errs = append(errs, fmt.Sprintf(
					"document %q: edit.label is required when edit is set", docID))
			}
		}
	}

	return errs
}

// validateStyles validates style definitions reference valid metamodel types.
func validateStyles(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string

	for _, typeName := range slices.Sorted(maps.Keys(cfg.Styles)) {
		for _, val := range slices.Sorted(maps.Keys(cfg.Styles[typeName])) {
			if _, err := ParseColor(cfg.Styles[typeName][val], cfg.OperatorColors()); err != nil {
				errs = append(errs, fmt.Sprintf("styles.%s.%s: %v", typeName, val, err))
			}
		}
	}

	for typeName := range cfg.Styles {
		// Check if it's a custom type in metamodel
		if _, ok := meta.Types[typeName]; ok {
			continue
		}
		// Check if it's used as a property type in any entity
		found := false
		for _, entDef := range meta.Entities {
			for _, propDef := range entDef.Properties {
				if propDef.Type == typeName {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf(
				"styles: type %q is not defined in metamodel", typeName))
		}
	}

	return errs
}

// validateCrossReferences validates that all cross-references between config sections are valid.
//
//nolint:gocognit // linear validation dispatcher: one independent config-vs-metamodel check per branch; splitting would scatter the rule set without lowering real complexity.
func validateCrossReferences(cfg *Config) []string {
	var errs []string

	// Validate list references to forms and views
	for listID, list := range cfg.Lists {
		if list.CreateForm != "" {
			if _, ok := cfg.Forms[list.CreateForm]; !ok {
				if suggestion := suggestForm(list.CreateForm, cfg); suggestion != "" {
					errs = append(errs, fmt.Sprintf(
						"list %q: references unknown form %q in create_form (did you mean %q?)",
						listID, list.CreateForm, suggestion))
				} else {
					errs = append(errs, fmt.Sprintf(
						"list %q: references unknown form %q in create_form",
						listID, list.CreateForm))
				}
			}
		}
		if list.EditForm != "" {
			if _, ok := cfg.Forms[list.EditForm]; !ok {
				if suggestion := suggestForm(list.EditForm, cfg); suggestion != "" {
					errs = append(errs, fmt.Sprintf(
						"list %q: references unknown form %q in edit_form (did you mean %q?)",
						listID, list.EditForm, suggestion))
				} else {
					errs = append(errs, fmt.Sprintf(
						"list %q: references unknown form %q in edit_form",
						listID, list.EditForm))
				}
			}
		}
		if list.DetailView != "" {
			if _, ok := cfg.Views[list.DetailView]; !ok {
				if suggestion := suggestView(list.DetailView, cfg); suggestion != "" {
					errs = append(errs, fmt.Sprintf(
						"list %q: references unknown view %q in detail_view (did you mean %q?)",
						listID, list.DetailView, suggestion))
				} else {
					errs = append(errs, fmt.Sprintf(
						"list %q: references unknown view %q in detail_view",
						listID, list.DetailView))
				}
			}
		}
	}

	return errs
}

// suggestForm finds a similar form name for typo suggestions.
func suggestForm(name string, cfg *Config) string {
	nameLower := strings.ToLower(name)
	for formName := range cfg.Forms {
		if strings.EqualFold(formName, name) {
			return formName
		}
		formNameLower := strings.ToLower(formName)
		if strings.Contains(formNameLower, nameLower) || strings.Contains(nameLower, formNameLower) {
			return formName
		}
	}

	return ""
}

// suggestView finds a similar view name for typo suggestions.
func suggestView(name string, cfg *Config) string {
	nameLower := strings.ToLower(name)
	for viewName := range cfg.Views {
		if strings.EqualFold(viewName, name) {
			return viewName
		}
		viewNameLower := strings.ToLower(viewName)
		if strings.Contains(viewNameLower, nameLower) || strings.Contains(nameLower, viewNameLower) {
			return viewName
		}
	}

	return ""
}

// Helper functions

func joinMapKeys(m map[string]bool) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "" { // skip empty string (default)
			keys = append(keys, k)
		}
	}
	natsort.Strings(keys)
	return strings.Join(keys, ", ")
}

// validateDocumentElevation checks the allow_acl_bypass declaration on a
// document (TKT-Y3JVFK). Three rules, each failing at config load rather than
// at render time so the author learns before deploying:
//
//  1. Only `read` is accepted. A document render is a GET; see the
//     DocumentConfig.AllowACLBypass godoc for why writes belong in an
//     automation action or a schedule instead.
//  2. Elevation REQUIRES permission:. Without it the render publishes whatever
//     the script reads to every principal. This is the one place a document's
//     permission: is mandatory — see the DocumentConfig.Permission godoc for
//     why it is optional otherwise.
//  3. Elevation only means something for a script: renderer. A command:
//     renderer is an external process that never sees the Lua bindings, so
//     allow_acl_bypass on one would be config naming a capability that cannot
//     apply — which "appears to work" and is worse than a missing field.
func validateDocumentElevation(docID string, doc DocumentConfig, hasScript bool) []string {
	if !doc.AllowACLBypass.Enabled() {
		return nil
	}

	var errs []string

	if doc.AllowACLBypass != metamodel.ACLBypassRead {
		errs = append(errs, fmt.Sprintf(
			"document %q: allow_acl_bypass must be %q on a document (got %q); a render is a GET, "+
				"so it must not mutate — use an automation action or a schedule for elevated writes",
			docID, metamodel.ACLBypassRead, doc.AllowACLBypass))
	}

	if doc.Permission == "" {
		errs = append(errs, fmt.Sprintf(
			"document %q: permission is required when allow_acl_bypass is set; an elevated render "+
				"reads past the caller's ACL, so without a permission it serves that data to every principal",
			docID))
	}

	if !hasScript {
		errs = append(errs, fmt.Sprintf(
			"document %q: allow_acl_bypass applies only to a script renderer; a command renderer "+
				"is an external process and never receives the Lua bindings it unlocks", docID))
	}

	return errs
}

// validateQueryScopes checks that every `query_scope:` on a list, kanban or
// navigation `entities:` entry names a scope its entity type declares.
//
// An unknown name is a LOAD ERROR rather than a fallback to unfiltered. The
// two failure directions are not symmetric: a refused config is fixed in
// seconds, while a silent fallback shows every archived row on a board the
// operator believed was scoped, and nothing on screen says so.
//
// The reserved `all` always resolves — it is implicit and means "no
// predicate", so a view may withdraw its type's default even when the type
// declares no scopes at all.
func validateQueryScopes(cfg *Config, meta *metamodel.Metamodel) []string {
	if cfg == nil || meta == nil {
		return nil
	}
	var errs []string
	for _, id := range slices.Sorted(maps.Keys(cfg.Lists)) {
		list := cfg.Lists[id]
		if list.IsMultiType() {
			continue
		}
		errs = append(errs, checkQueryScopeRef(meta, "list", id, list.EntityType, list.QueryScope)...)
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Kanbans)) {
		kanban := cfg.Kanbans[id]
		errs = append(errs, checkQueryScopeRef(meta, "kanban", id, kanban.EntityType, kanban.QueryScope)...)
	}
	for _, nav := range AllNavEntitiesEntries(cfg) {
		errs = append(errs, checkQueryScopeRef(meta, "navigation entities", nav.Entities, nav.Entities, nav.QueryScope)...)
	}
	return errs
}

// checkQueryScopeRef resolves one `query_scope:` reference.
func checkQueryScopeRef(
	meta *metamodel.Metamodel, kind, id, entityType, scope string,
) []string {
	if scope == "" || scope == metamodel.AllQueryScopeName {
		return nil
	}
	def, ok := meta.GetEntityDef(entityType)
	if !ok {
		// The unknown entity type is already reported by validateLists /
		// validateKanbans / validateNavEntities; adding a second error about a scope on a type that
		// does not exist would be noise.
		return nil
	}
	if _, ok := def.QueryScopes[scope]; ok {
		return nil
	}
	declared := slices.Sorted(maps.Keys(def.QueryScopes))
	if len(declared) == 0 {
		return []string{fmt.Sprintf(
			"%s %q: query_scope %q is not declared — entity type %q declares no query_scopes:",
			kind, id, scope, entityType)}
	}
	return []string{fmt.Sprintf(
		"%s %q: query_scope %q is not declared on entity type %q (declared: %s, plus the implicit %q)",
		kind, id, scope, entityType, strings.Join(declared, ", "), metamodel.AllQueryScopeName)}
}

// validateSectionRelationFields checks `relation:` fields (TKT-CADCFX). A
// relation field stands for the entry's edges, so it is valid only in an entry
// properties section, on a relation that starts at the entry type, or that ends
// at it for `direction: incoming`.
func validateSectionRelationFields(
	viewID string, i int, s ViewSection, entryType string, meta *metamodel.Metamodel,
) []string {
	var errs []string
	for j, f := range s.Fields {
		if f.Relation == "" {
			continue
		}
		prefix := fmt.Sprintf("view %q: section[%d] field[%d]", viewID, i, j)
		if f.Property != "" {
			errs = append(errs, prefix+" sets both property and relation; set one")
			continue
		}
		if s.Source != "entry" || s.Display != "properties" {
			errs = append(errs,
				prefix+": a relation field is only valid in a section with source: entry and display: properties")
			continue
		}
		if f.Widget != "" {
			errs = append(errs, prefix+": widget does not apply to a relation field")
		}
		def, ok := meta.GetRelationDef(f.Relation)
		if !ok {
			errs = append(errs, fmt.Sprintf("%s references unknown relation %q", prefix, f.Relation))
			continue
		}
		own, other, verb := def.From, def.To, "start"
		if f.Direction.IsIncoming() {
			own, other, verb = def.To, def.From, "end"
		}
		if !slices.Contains(own, entryType) {
			errs = append(errs, fmt.Sprintf(
				"%s: relation %q does not %s at entity type %q", prefix, f.Relation, verb, entryType))
		}
		if f.Direction.IsIncoming() && def.Scope.IsContent() {
			errs = append(errs, validateIncomingContentScope(prefix, f.Relation, def.From, meta)...)
		}
		if f.StyleFrom != "" {
			errs = append(errs, validateStyleFrom(prefix, f.StyleFrom, other, meta)...)
		}
	}
	for j, f := range s.Fields {
		switch f.Direction {
		case "", DirectionOutgoing, DirectionIncoming:
		default:
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] field[%d]: invalid direction %q (must be 'outgoing' or 'incoming')",
				viewID, i, j, f.Direction))
		}
		if f.Direction != "" && f.Relation == "" {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] field[%d]: direction applies only to a relation field", viewID, i, j))
		}
		if f.StyleFrom != "" && f.Relation == "" {
			errs = append(errs, fmt.Sprintf(
				"view %q: section[%d] field[%d]: style_from applies only to a relation field", viewID, i, j))
		}
	}
	return errs
}

// validateIncomingContentScope refuses an incoming field on a content-scoped
// relation from a type with faces. Such an edge belongs to one face of its
// source, and a view reads the other end without a face, so the field would
// always be empty.
func validateIncomingContentScope(prefix, relation string, sources []string, meta *metamodel.Metamodel) []string {
	var errs []string
	for _, t := range sources {
		if len(metamodel.FacesOf(meta, t)) > 0 {
			errs = append(errs, fmt.Sprintf(
				"%s: relation %q has scope: content and starts at %q, which has faces; "+
					"an incoming relation field cannot show it", prefix, relation, t))
		}
	}
	return errs
}

// validateStyleFrom checks that every type in targets, the types a relation
// field shows, has styleFrom as an enum property, so each can be colored.
func validateStyleFrom(prefix, styleFrom string, targets []string, meta *metamodel.Metamodel) []string {
	var errs []string
	for _, t := range targets {
		def, ok := meta.GetEntityDef(t)
		if !ok {
			continue
		}
		pd, ok := def.Properties[styleFrom]
		if !ok {
			errs = append(errs, fmt.Sprintf("%s: style_from %q is not a property of %q", prefix, styleFrom, t))
			continue
		}
		if len(pd.Values) == 0 && len(meta.Types[pd.Type].Values) == 0 {
			errs = append(errs, fmt.Sprintf(
				"%s: style_from %q on %q is not an enum property", prefix, styleFrom, t))
		}
	}
	return errs
}

// cardDisplayCount is the one accepted card field `display:` value.
const cardDisplayCount = "count"

// checkCardFieldCounts validates the shapes of a kanban card field that
// stand for a served extra rather than a property: `display: count` on a
// relation, and `comments: true` and `busy: <channel type>` on their own.
// [ValidateChannels] checks the busy channel type against realtime.yaml.
func checkCardFieldCounts(
	kanbanID string, i int, f KanbanCardField, entityType string, meta *metamodel.Metamodel,
) []string {
	var errs []string
	at := fmt.Sprintf("kanban %q: card.fields[%d]", kanbanID, i)
	if f.Display != "" {
		switch {
		case f.Display != cardDisplayCount:
			errs = append(errs, fmt.Sprintf("%s: display %q is not supported (only %q)", at, f.Display, cardDisplayCount))
		case f.Relation == "":
			errs = append(errs, fmt.Sprintf("%s: display: %s needs a relation", at, cardDisplayCount))
		}
	}
	if f.Comments {
		if f.Property != "" || f.Relation != "" {
			errs = append(errs, at+": comments cannot be combined with property or relation")
		}
		if !metamodel.NewCommentPolicy(meta).Commentable(entityType) {
			errs = append(errs, fmt.Sprintf("%s: comments are not enabled for entity type %q", at, entityType))
		}
	}
	if f.Busy != "" && (f.Property != "" || f.Relation != "" || f.Comments || f.Display != "") {
		errs = append(errs, at+": busy cannot be combined with property, relation, comments or display")
	}
	return errs
}

// refuseKanbanOnlyFields rejects the kanban-only card field shapes on the
// other surfaces that share [KanbanCardField]: the count shapes, the busy
// indicator and a related property (relation plus property). Calendar chips
// and gantt tooltips are not served counts, busy state or related entities,
// so accepting the keys there would load and render nothing.
func refuseKanbanOnlyFields(prefix string, f KanbanCardField) []string {
	var errs []string
	if f.Display != "" {
		errs = append(errs, prefix+": display is only supported on kanban card fields")
	}
	if f.Comments {
		errs = append(errs, prefix+": comments is only supported on kanban card fields")
	}
	if f.Busy != "" {
		errs = append(errs, prefix+": busy is only supported on kanban card fields")
	}
	if f.Relation != "" && f.Property != "" {
		errs = append(errs, prefix+": a related property (relation with property) is only supported on kanban card fields")
	}
	return errs
}

// isRelatedProperty reports whether f is the kanban-only related-property
// shape, which [refuseKanbanOnlyFields] has already reported.
func (f KanbanCardField) isRelatedProperty() bool {
	return f.Relation != "" && f.Property != ""
}

// filterPropertyProblem checks that a config filter names a known property
// that can be filtered: rows properties cannot (TKT-0VGEGH3).
func filterPropertyProblem(def *metamodel.EntityDef, at, prop string) []string {
	pd, ok := def.Properties[prop]
	switch {
	case !ok:
		return []string{fmt.Sprintf("%s references unknown property %q", at, prop)}
	case pd.Type == metamodel.PropertyTypeRows:
		return []string{fmt.Sprintf("%s names rows property %q, which cannot be filtered", at, prop)}
	}
	return nil
}

// unknownNavRefs reports the list, kanban, calendar, gantt, grid and sankey
// names of nav that the config does not declare.
func unknownNavRefs(nav NavigationEntry, cfg *Config) []string {
	var errs []string
	check := func(kind, name string, known bool) {
		if name != "" && !known {
			errs = append(errs, fmt.Sprintf("references unknown %s %q", kind, name))
		}
	}
	_, ok := cfg.Lists[nav.List]
	check("list", nav.List, ok)
	_, ok = cfg.Kanbans[nav.Kanban]
	check("kanban", nav.Kanban, ok)
	_, ok = cfg.Calendars[nav.Calendar]
	check("calendar", nav.Calendar, ok)
	_, ok = cfg.Gantts[nav.Gantt]
	check("gantt", nav.Gantt, ok)
	_, ok = cfg.Grids[nav.Grid]
	check("grid", nav.Grid, ok)
	_, ok = cfg.Sankeys[nav.Sankey]
	check("sankey", nav.Sankey, ok)
	return errs
}
