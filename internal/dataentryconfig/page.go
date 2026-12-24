package dataentryconfig

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/texthazard"
)

// Page is a named screen that shows several views of one subject as tabs, such
// as a board, a table and a timeline of the same tickets (TKT-ITQ0HL).
//
// The tabs belong to the page, not to the navigation entry that links to it.
// A bookmarked URL names the page and has no navigation entry to take tabs
// from, and one view can sit under several entries, so the tab bar is the
// same however the user arrived.
//
// A page with EntityType is an entity page: it shows one entity of that type,
// the anchor, named in the URL as `/p/<page>/<entity>/<tab>`. Each tab shows
// its view narrowed to what the anchor is related to (see [PageTabScope]).
type Page struct {
	PageHeader `yaml:",inline"`
	// Tabs are the views of the page, in tab-bar order. At least one.
	Tabs []PageTab `yaml:"tabs" json:"tabs"`
	// Mode is how the tabs are shown: [PageModeTabs] (the default when
	// empty) or [PageModeSteps].
	Mode PageMode `yaml:"mode,omitempty" json:"mode,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
	// Assign is what an item gets when it is dropped on a sidebar entry that
	// links to this page's entity (`items_from`, `entities:`). Only an entity
	// page takes it. See [Assign].
	Assign *Assign `yaml:"assign,omitempty" json:"assign,omitempty"`
}

// PageMode says how a [Page] shows its tabs.
type PageMode string

const (
	// PageModeTabs shows the tabs as a tab bar. The default.
	PageModeTabs PageMode = "tabs"
	// PageModeSteps shows the tabs as numbered steps with Back and Next, for
	// a session that walks through the views in order, such as a workshop.
	// The page can then be presented: the SPA hides the sidebar and enlarges
	// the view.
	PageModeSteps PageMode = "steps"
)

// IsSteps reports whether the page shows its tabs as steps.
func (p Page) IsSteps() bool {
	return p.Mode == PageModeSteps
}

// maxPagePromptLen is the longest [PageTab.Prompt], in characters. A prompt is
// one question on screen, not a text.
const maxPagePromptLen = 280

// PageHeader is what the header of a [Page] shows. The sidebar payload
// (apiwire's SidebarPage) embeds it too, so the two cannot drift.
type PageHeader struct {
	// Label is the page title in the header, and the sidebar label of a
	// `page:` navigation entry that sets none. Required. On an entity page
	// the header shows the anchor's title, and Label names the kind of page.
	Label string `yaml:"label" json:"label"`
	// Icon is an optional glyph name, validated like a navigation entry icon.
	Icon string `yaml:"icon,omitempty" json:"icon,omitempty"`
	// Header is admin-authored markdown shown below the page title, above
	// the tabs, like a list's [List.Header]. Clients sanitize it when they
	// render it. Empty shows nothing.
	Header string `yaml:"header,omitempty" json:"header,omitempty"`
	// EntityType makes this an entity page for entities of that type.
	EntityType string `yaml:"entity_type,omitempty" json:"entity_type,omitempty"`
	// Badge names a property of EntityType whose value the header shows as
	// a pill beside the anchor's title. Only on an entity page.
	Badge string `yaml:"badge,omitempty" json:"badge,omitempty"`
	// ReplacesDetail makes this page its type's detail page: the SPA opens
	// its detail tab for every link to an entity of the type, instead of
	// `/entity/<type>/<id>` (TKT-PUIG4HD). Needs a detail tab. At most one
	// page per entity type sets it.
	ReplacesDetail bool `yaml:"replaces_detail,omitempty" json:"replaces_detail,omitempty"`
}

// PageTab is one tab of a [Page]: a navigation destination with an id for
// the URL, `/p/<page>/<tab>`.
//
// Exactly one of List, Kanban, Calendar, Gantt, Dashboard, Document and
// Detail is set. Enforced by validatePages.
type PageTab struct {
	// ID names the tab in the URL. It must match [urlSegmentPattern] and be
	// unique within the page.
	ID string `yaml:"id" json:"id"`
	// Label is the tab's text. Required.
	Label string `yaml:"label" json:"label"`
	// Icon is an optional glyph name.
	Icon string `yaml:"icon,omitempty" json:"icon,omitempty"`
	// Permission hides the tab from principals who do not hold the named
	// global ACL permission. It has the semantics of
	// [NavigationEntry.Permission]: a UX filter, not access control.
	Permission string `yaml:"permission,omitempty" json:"permission,omitempty"`

	List      string       `yaml:"list,omitempty" json:"list,omitempty"`
	Kanban    string       `yaml:"kanban,omitempty" json:"kanban,omitempty"`
	Calendar  string       `yaml:"calendar,omitempty" json:"calendar,omitempty"`
	Gantt     string       `yaml:"gantt,omitempty" json:"gantt,omitempty"`
	Dashboard DashboardRef `yaml:"dashboard,omitempty" json:"dashboard,omitempty"`
	// Document names a standalone document, as on a navigation entry.
	Document string `yaml:"document,omitempty" json:"document,omitempty"`
	// Detail shows the page's anchor in its type's detail view, the screen
	// `/entity/<type>/<id>` shows (TKT-PUIG4HD). Only on an entity page, with
	// `scope: root`, at most one per page. Such a
	// page can replace the type's detail screen (see
	// [PageHeader.ReplacesDetail]).
	Detail bool `yaml:"detail,omitempty" json:"detail,omitempty"`

	// Prompt is the question a step puts to the room, shown large above the
	// view. Only on a page with mode: steps. Plain text, at most
	// [maxPagePromptLen] characters.
	Prompt string `yaml:"prompt,omitempty" json:"prompt,omitempty"`

	// Walk shows the rows of the tab's list one at a time, each in its own
	// detail view, with its position and controls for the previous and next
	// row (TKT-M07C97Y). Only on a list tab of a page with mode: steps. The
	// rows are the ones the list shows the principal, in the list's order.
	Walk bool `yaml:"walk,omitempty" json:"walk,omitempty"`

	// DoneWhen is a predicate expression over the tab's list entity type, in
	// the language of a list `condition:` (TKT-MWZF0UO). The step is done
	// when the list shows the principal at least one row and every row it
	// shows satisfies the expression. Only on a list tab of a page with
	// mode: steps. Advisory: the step bar shows a check and nothing is
	// blocked. Compiled at config load (conditionlint.CompileViewConditions)
	// and evaluated per principal by `/api/v1/_page_status`.
	DoneWhen string `yaml:"done_when,omitempty" json:"done_when,omitempty"`

	// Scope narrows the tab to the page's anchor entity. Required on every
	// tab of an entity page, and refused on any other page.
	//
	// Nil: accepted on a page without entity_type, where it means "unscoped".
	Scope *PageTabScope `yaml:"scope,omitempty" json:"scope,omitempty"`
}

// PageTabScope says how a tab of an entity page narrows to the anchor.
//
// Written as `scope: root`, as a mapping `scope: {relation, direction}`, or
// as a mapping `scope: {along, max_depth}`:
//   - Relation (list and kanban tabs) keeps the rows the anchor reaches over
//     that relation. Direction is from the anchor's point of view, as in view
//     sections: outgoing means anchor --relation--> row. Left out, it is
//     inferred from the metamodel like every other relation binding.
//   - Along (list and kanban tabs) keeps every row of the tab's type that a
//     walk from the anchor visits (TKT-EEPNKCM). It lists relation segments
//     in the syntax of an `along:` roll-up; a `*` segment repeats, so it
//     reaches descendants at any depth up to MaxDepth hops. See
//     [ResolveWalk].
//   - Root starts the tab at the anchor. A gantt tab draws the timeline from
//     the anchor down, as a drill into the anchor does. A document tab
//     renders an entity-anchored document with the anchor as its entry. A
//     dashboard tab shows an entity dashboard counted for the anchor.
//
// A card of an entity dashboard takes the relation form too (see
// [DashboardCard.Scope]).
//
// The scope is configuration only. A request names a page and a tab, never a
// relation, so a caller cannot make a list narrow by something the operator
// did not declare.
type PageTabScope struct {
	Root      bool      `yaml:"-" json:"root,omitempty"`
	Relation  string    `yaml:"relation,omitempty" json:"relation,omitempty"`
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
	Along     []string  `yaml:"along,omitempty" json:"along,omitempty"`
	// MaxDepth caps the hops of an Along walk, from 1 to [MaxWalkDepth].
	// Required when a segment repeats; left out, it is the number of
	// segments.
	MaxDepth int `yaml:"max_depth,omitempty" json:"max_depth,omitempty"`
}

// MaxWalkDepth is the most hops an Along scope may take. It is the store's
// cap on one walk (store.MaxAlongDepth); a test in httpapi pins the two.
const MaxWalkDepth = 32

// IsWalk reports whether the scope is the Along form.
func (s PageTabScope) IsWalk() bool { return len(s.Along) > 0 }

// NarrowsToAnchor reports whether the scope narrows to the anchor's rows, by one
// relation or by a walk, rather than starting at the anchor.
func (s PageTabScope) NarrowsToAnchor() bool { return !s.Root && (s.Relation != "" || s.IsWalk()) }

// ResolveWalk resolves the Along scope s from the anchor's type: its steps,
// the hop cap, and every problem that keeps it from loading. A tab's walk
// fans out (a repeated segment may walk to every child) and infers the
// direction of a canonical relation name by [metamodel.AlongRules]
// InferIncoming: unlike a one-relation scope, a self-relation is not
// ambiguous, because the inverse name walks the other way. A
// function, not a method, so that [metamodel.AlongStep] stays off the
// method set of [PageTabScope], which the public packages reach.
func ResolveWalk(
	s PageTabScope, anchorType string, meta *metamodel.Metamodel,
) (steps []metamodel.AlongStep, depth int, problems []string) {
	steps, _, problems = metamodel.ResolveAlong(meta, anchorType, s.Along,
		metamodel.AlongRules{FanOut: true, InferIncoming: true})
	repeats, once := 0, 0
	for _, raw := range s.Along {
		if _, r := metamodel.ParseAlongSegment(raw); r {
			repeats++
		} else {
			once++
		}
	}
	depth = s.MaxDepth
	switch {
	case depth == 0 && repeats > 0:
		problems = append(problems, fmt.Sprintf("a repeated segment needs max_depth, from 1 to %d", MaxWalkDepth))
	case depth == 0:
		depth = once
	case depth < 1 || depth > MaxWalkDepth:
		problems = append(problems, fmt.Sprintf("max_depth %d is outside 1 to %d", depth, MaxWalkDepth))
	case depth < once:
		problems = append(problems, fmt.Sprintf("max_depth %d is less than the %d segments walked once, "+
			"so the walk never reaches its end", depth, once))
	}
	if len(s.Along) > MaxWalkDepth {
		problems = append(problems, fmt.Sprintf("along lists %d segments; the most is %d", len(s.Along), MaxWalkDepth))
	}
	return steps, depth, problems
}

// WalkEndTypes returns the types the last segments of a resolved walk
// reach: the types a row of the tab can have where the walk may end.
func WalkEndTypes(steps []metamodel.AlongStep) map[string]bool {
	out := map[string]bool{}
	for _, j := range metamodel.AlongStepEnds(steps) {
		for _, t := range steps[j].Reaches {
			out[t] = true
		}
	}
	return out
}

// PageScopeRoot is the scalar form of a gantt tab's scope.
const PageScopeRoot = "root"

// UnmarshalYAML accepts `root` and the relation mapping.
func (s *PageTabScope) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		if strings.TrimSpace(value.Value) != PageScopeRoot {
			return fmt.Errorf("invalid scope at line %d: %q (must be %q or a mapping with relation or along)",
				value.Line, value.Value, PageScopeRoot)
		}
		*s = PageTabScope{Root: true}
		return nil
	case yaml.MappingNode:
		for i := 0; i+1 < len(value.Content); i += 2 {
			switch key := value.Content[i].Value; key {
			case "relation", "direction", "along", "max_depth":
			default:
				return fmt.Errorf("invalid scope at line %d: unknown key %q (valid: along, direction, max_depth, relation)",
					value.Content[i].Line, key)
			}
		}
		// Alias to avoid recursing into this method.
		type rawScope PageTabScope
		var raw rawScope
		if err := value.Decode(&raw); err != nil {
			return fmt.Errorf("invalid scope: %w", err)
		}
		*s = PageTabScope(raw)
		return nil
	default:
		return fmt.Errorf("invalid scope at line %d: got %s, must be %q or a mapping",
			value.Line, yamlKindName(value.Kind), PageScopeRoot)
	}
}

// ResolvedDirection returns the scope's direction, inferred from the
// metamodel when the config leaves it out. anchorType is the page's
// entity_type. An ambiguous or unresolvable relation is a load error, so on a
// validated config the inferred answer is the only one.
func (s PageTabScope) ResolvedDirection(anchorType string, meta *metamodel.Metamodel) Direction {
	if s.Direction != "" {
		return s.Direction
	}
	dir, _ := InferDirection(anchorType, s.Relation, meta)
	return dir
}

// IsEntityPage reports whether the page shows one entity (see [Page]).
func (p Page) IsEntityPage() bool {
	return p.EntityType != ""
}

// Tab returns the tab with the given id.
func (p Page) Tab(id string) (PageTab, bool) {
	for _, t := range p.Tabs {
		if t.ID == id {
			return t, true
		}
	}
	return PageTab{}, false
}

// Destination returns the tab as a navigation entry, so the checks and
// conversions written for a navigation destination apply to a tab unchanged.
// A detail tab has no navigation destination: it names no view, and only an
// entity page, which is never a navigation entry, may hold one.
func (t PageTab) Destination() NavigationEntry {
	return NavigationEntry{
		Label:      t.Label,
		Icon:       t.Icon,
		Permission: t.Permission,
		List:       t.List,
		Kanban:     t.Kanban,
		NavChart: NavChart{
			Calendar: t.Calendar,
			Gantt:    t.Gantt,
		},
		Dashboard: t.Dashboard,
		Document:  t.Document,
	}
}

// destinationCount is the number of destination keys the tab sets.
func (t PageTab) destinationCount() int {
	n := 0
	for _, set := range []bool{
		t.List != "", t.Kanban != "", t.Calendar != "", t.Gantt != "", t.Dashboard.IsSet(), t.Document != "",
		t.Detail,
	} {
		if set {
			n++
		}
	}
	return n
}

// urlSegmentPattern is the shape of a page id and a tab id: short,
// lowercase and safe as a URL path segment. The same shape as a space id.
var urlSegmentPattern = spaceIDPattern

// pageTabDestinations names the keys a tab may set, for error messages.
const pageTabDestinations = "list, kanban, calendar, gantt, dashboard, document or detail"

// NavEntryList returns the list whose rows a navigation entry's `status:`
// rules count: the entry's own list, or for a `page:` entry the list of the
// page's first tab. Empty when there is none.
func (c *Config) NavEntryList(entry NavigationEntry) string {
	if entry.List != "" || entry.Page == "" || c == nil {
		return entry.List
	}
	page, ok := c.Pages[entry.Page]
	if !ok || len(page.Tabs) == 0 {
		return ""
	}
	return page.Tabs[0].List
}

// validatePages checks `pages:`. Every error names the page, and the tab
// where there is one, so an author can find the line.
func validatePages(cfg *Config, meta *metamodel.Metamodel) []string {
	var errs []string
	for _, id := range slices.Sorted(maps.Keys(cfg.Pages)) {
		page := cfg.Pages[id]
		name := fmt.Sprintf("pages[%s]", id)
		if !urlSegmentPattern.MatchString(id) {
			errs = append(errs, fmt.Sprintf("%s: invalid id %q (must match %s)", name, id, urlSegmentPattern))
		}
		if strings.TrimSpace(page.Label) == "" {
			errs = append(errs, name+": label is required")
		}
		errs = append(errs, validateIconName(page.Icon, name)...)
		if len(page.Tabs) == 0 {
			errs = append(errs, name+": tabs is required (at least one tab)")
		}
		errs = append(errs, validateEntityPage(name, page, meta)...)
		if page.Mode != "" && page.Mode != PageModeTabs && page.Mode != PageModeSteps {
			errs = append(errs, fmt.Sprintf("%s: unknown mode %q (valid: %s, %s)",
				name, page.Mode, PageModeTabs, PageModeSteps))
		}
		seen := make(map[string]bool, len(page.Tabs))
		for i, tab := range page.Tabs {
			errs = append(errs, validatePageTab(cfg, name, page.EntityType, i, tab, seen)...)
			errs = append(errs, validatePagePrompt(name, page, i, tab)...)
			errs = append(errs, validateStepListOptions(name, page, i, tab)...)
			errs = append(errs, validatePageTabScope(cfg, meta, name, page, i, tab)...)
		}
	}
	errs = append(errs, validateDetailPages(cfg)...)
	return errs
}

// validatePagePrompt checks a tab's prompt: only on a steps page, short, and
// free of display hazards (see [texthazard.Find]), which could hide or
// reorder text on a screen the whole room reads. A line break is one too: a
// prompt is one line.
func validatePagePrompt(pageName string, page Page, i int, tab PageTab) []string {
	if tab.Prompt == "" {
		return nil
	}
	name := pageTabName(pageName, i, tab)
	switch {
	case !page.IsSteps():
		return []string{name + ": prompt needs mode: steps on the page"}
	case utf8.RuneCountInString(tab.Prompt) > maxPagePromptLen:
		return []string{fmt.Sprintf("%s: prompt is longer than %d characters", name, maxPagePromptLen)}
	}
	if r, bad := texthazard.Find(tab.Prompt); bad {
		return []string{fmt.Sprintf("%s: prompt contains the invisible or control character %U", name, r)}
	}
	return nil
}

// validateStepListOptions checks a tab's walk and done_when. Both work on the
// rows of a list, and both belong to a session that moves through steps, so
// both need a list tab on a steps page. conditionlint.CompileViewConditions
// compiles the done_when expression itself, since that needs the metamodel.
func validateStepListOptions(pageName string, page Page, i int, tab PageTab) []string {
	var errs []string
	name := pageTabName(pageName, i, tab)
	for _, opt := range []struct {
		key string
		set bool
	}{{"walk", tab.Walk}, {"done_when", tab.DoneWhen != ""}} {
		switch {
		case !opt.set:
		case !page.IsSteps():
			errs = append(errs, fmt.Sprintf("%s: %s needs mode: steps on the page", name, opt.key))
		case tab.List == "" && tab.destinationCount() > 0:
			errs = append(errs, fmt.Sprintf("%s: %s needs a list tab (it works on the rows of a list)",
				name, opt.key))
		}
	}
	if tab.DoneWhen != "" && strings.TrimSpace(tab.DoneWhen) == "" {
		errs = append(errs, name+": done_when is blank")
	}
	return errs
}

// PageDoneConditionID names a tab's compiled done_when in the view condition
// lookup: the page id and the tab id. Neither may contain a slash (see
// urlSegmentPattern), so the pair is unambiguous.
func PageDoneConditionID(page, tab string) string {
	return page + "/" + tab
}

// PageDoneEntry is a tab that declares done_when, with the id of its page
// and the entity type of its list.
type PageDoneEntry struct {
	Page       string
	Tab        PageTab
	EntityType string
}

// PageDoneEntries returns every list tab that declares done_when, in page id
// order and then tab order. A tab whose list is unknown is left out, since
// validatePages reports it.
func PageDoneEntries(cfg *Config) []PageDoneEntry {
	if cfg == nil {
		return nil
	}
	var out []PageDoneEntry
	for _, id := range slices.Sorted(maps.Keys(cfg.Pages)) {
		for _, tab := range cfg.Pages[id].Tabs {
			if tab.DoneWhen == "" || tab.List == "" {
				continue
			}
			list, ok := cfg.Lists[tab.List]
			if !ok || list.IsMultiType() {
				continue
			}
			out = append(out, PageDoneEntry{Page: id, Tab: tab, EntityType: list.EntityType})
		}
	}
	return out
}

// pageTabName names a tab in an error: by id when the id is usable, by
// position otherwise.
func pageTabName(pageName string, i int, tab PageTab) string {
	if tab.ID == "" || !urlSegmentPattern.MatchString(tab.ID) {
		return fmt.Sprintf("%s.tabs[%d]", pageName, i)
	}
	return fmt.Sprintf("%s.tabs[%s]", pageName, tab.ID)
}

// validateEntityPage checks a page's entity_type and badge.
func validateEntityPage(name string, page Page, meta *metamodel.Metamodel) []string {
	if !page.IsEntityPage() {
		if page.Badge != "" {
			return []string{name + ": badge needs entity_type (only an entity page has an entity to show)"}
		}
		return nil
	}
	if meta == nil {
		return nil
	}
	def, ok := meta.GetEntityDef(page.EntityType)
	if !ok {
		return []string{fmt.Sprintf("%s: unknown entity_type %q", name, page.EntityType)}
	}
	if page.Badge != "" {
		if _, ok := def.Properties[page.Badge]; !ok {
			return []string{fmt.Sprintf("%s: badge property %q not in metamodel for entity %q",
				name, page.Badge, page.EntityType)}
		}
	}
	return nil
}

// validatePageTabScope checks a tab's scope against its page. An entity page
// needs every tab scoped, because an unscoped tab would show the whole type
// under one entity's title. Any other page has no anchor to scope to.
func validatePageTabScope(
	cfg *Config, meta *metamodel.Metamodel, pageName string, page Page, i int, tab PageTab,
) []string {
	name := pageTabName(pageName, i, tab)
	if !page.IsEntityPage() {
		if tab.Scope != nil {
			return []string{name + ": scope needs entity_type on the page (only an entity page has an anchor)"}
		}
		return nil
	}
	switch {
	case tab.List != "" || tab.Kanban != "":
		return validateRelationScope(cfg, meta, name, page.EntityType, tab)
	case tab.Gantt != "":
		return validateRootScope(cfg, meta, name, page.EntityType, tab)
	case tab.Document != "" || tab.Dashboard.IsSet():
		return validateAnchoredScope(cfg, name, page.EntityType, tab)
	case tab.Detail:
		if tab.Scope == nil || !tab.Scope.Root {
			return []string{name + ": a detail tab needs scope: root (it shows the page's entity)"}
		}
		return nil
	case tab.destinationCount() == 0:
		return nil // reported by validatePageTab
	default:
		return []string{name + ": an entity page can only show list, kanban, gantt, document, " +
			"dashboard and detail tabs (a calendar cannot be scoped to the page's entity)"}
	}
}

// validateDetailPages checks detail tabs and replaces_detail. A detail tab
// needs an entity page and a page has at most one. A detail page needs a
// detail tab to open, and an entity type has at most one, because every link
// to an entity of the type opens it.
func validateDetailPages(cfg *Config) []string {
	var errs []string
	owner := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(cfg.Pages)) {
		page := cfg.Pages[id]
		name := fmt.Sprintf("pages[%s]", id)
		n := 0
		for i, tab := range page.Tabs {
			if !tab.Detail {
				continue
			}
			n++
			if !page.IsEntityPage() {
				errs = append(errs, pageTabName(name, i, tab)+": detail needs entity_type on the page")
			}
		}
		if n > 1 {
			errs = append(errs, name+": more than one detail tab")
		}
		switch {
		case !page.ReplacesDetail:
		case !page.IsEntityPage():
			errs = append(errs, name+": replaces_detail needs entity_type")
		case n == 0:
			errs = append(errs, name+": replaces_detail needs a tab with detail: true")
		case owner[page.EntityType] != "":
			errs = append(errs, fmt.Sprintf("%s: entity_type %q already has a detail page (pages[%s])",
				name, page.EntityType, owner[page.EntityType]))
		default:
			owner[page.EntityType] = id
		}
	}
	return errs
}

// validateAnchoredScope checks a document or dashboard tab of an entity page.
// It needs `scope: root`, and its view must be about one entity of the
// page's type: an entity-anchored document or an entity dashboard. A
// standalone document or a plain dashboard would show company-wide content
// under one entity's title.
func validateAnchoredScope(cfg *Config, name, anchorType string, tab PageTab) []string {
	if tab.Scope == nil || !tab.Scope.Root {
		return []string{name + ": a document or dashboard tab on an entity page needs scope: root"}
	}
	if tab.Document != "" {
		doc, ok := cfg.Documents[tab.Document]
		switch {
		case !ok:
			return nil // reported by validatePageTab
		case doc.EntityType != anchorType:
			return []string{fmt.Sprintf("%s: document %q must have entity_type %q to render for the page's entity",
				name, tab.Document, anchorType)}
		}
		return nil
	}
	if tab.Dashboard.IsDefault() {
		return []string{name + ": the default dashboard has no entity_type, so it cannot be scoped to the " +
			"page's entity (name a dashboard under dashboards: with entity_type " + strconv.Quote(anchorType) + ")"}
	}
	d, ok := cfg.Dashboards[string(tab.Dashboard)]
	if ok && d.EntityType != anchorType {
		return []string{fmt.Sprintf("%s: dashboard %q must have entity_type %q to count for the page's entity",
			name, string(tab.Dashboard), anchorType)}
	}
	return nil // an unknown dashboard is reported by validatePageTab
}

// validateRelationScope checks the relation scope of a list or kanban tab:
// the relation must connect the anchor type to the tab's type in the scope's
// direction, or the tab would always be empty.
func validateRelationScope(cfg *Config, meta *metamodel.Metamodel, name, anchorType string, tab PageTab) []string {
	sc := tab.Scope
	switch {
	case sc == nil:
		return []string{name + ": scope is required on an entity page (set scope: {relation, direction})"}
	case sc.Root:
		return []string{name + ": scope: root is only for a gantt tab (a list or kanban needs a relation)"}
	case !sc.NarrowsToAnchor():
		return []string{name + ": scope.relation or scope.along is required"}
	}
	if cfg.IsMultiTypeList(tab.List) {
		if sc.IsWalk() {
			return []string{name + ": scope.along needs a list of one entity type"}
		}
		return nil
	}
	rowType := cfg.Lists[tab.List].EntityType
	if tab.Kanban != "" {
		rowType = cfg.Kanbans[tab.Kanban].EntityType
	}
	return checkAnchorScope(meta, name, anchorType, rowType, *sc)
}

// checkAnchorScope checks a relation or walk scope of a list, kanban or
// dashboard card against the anchor and row types.
func checkAnchorScope(meta *metamodel.Metamodel, name, anchorType, rowType string, sc PageTabScope) []string {
	if sc.IsWalk() {
		return checkAnchorWalk(meta, name, anchorType, rowType, sc)
	}
	return checkAnchorRelation(meta, name, anchorType, rowType, sc)
}

// checkAnchorWalk checks an along scope: it takes no relation or direction,
// every segment resolves from the anchor type, the depth is in range, and a
// segment the walk may end on reaches the row type, so the rows are not
// always empty.
func checkAnchorWalk(meta *metamodel.Metamodel, name, anchorType, rowType string, sc PageTabScope) []string {
	if sc.Relation != "" || sc.Direction != "" {
		return []string{name + ": scope.along cannot be combined with scope.relation or scope.direction"}
	}
	if meta == nil || rowType == "" {
		return nil
	}
	steps, _, problems := ResolveWalk(sc, anchorType, meta)
	errs := make([]string, 0, len(problems))
	for _, p := range problems {
		errs = append(errs, name+": scope: "+p)
	}
	if len(errs) > 0 {
		return errs
	}
	if !WalkEndTypes(steps)[rowType] {
		return []string{fmt.Sprintf("%s: scope.along %v does not end at %q, the tab's entity type",
			name, sc.Along, rowType)}
	}
	if mid := walkMidSegment(steps, rowType); mid >= 0 {
		return []string{fmt.Sprintf("%s: scope.along segment %q reaches %q before the walk can end; "+
			"the rows are the %q entities reached by the last segments only",
			name, sc.Along[mid], rowType, rowType)}
	}
	return nil
}

// walkMidSegment returns the first segment that reaches rowType but that
// the walk cannot end on, or -1. The store judges whether a visit is a row
// at the entity's first arrival, so a row type reached mid-walk would list
// the entities on the way rather than those at the end.
func walkMidSegment(steps []metamodel.AlongStep, rowType string) int {
	ends := metamodel.AlongStepEnds(steps)
	for j, s := range steps {
		if !slices.Contains(ends, j) && slices.Contains(s.Reaches, rowType) {
			return j
		}
	}
	return -1
}

// checkAnchorRelation checks that a relation scope connects the anchor type
// to the row type in the scope's direction, so the narrowed rows are not
// always empty. name prefixes each error. An empty rowType is an unknown
// view, reported elsewhere.
func checkAnchorRelation(meta *metamodel.Metamodel, name, anchorType, rowType string, sc PageTabScope) []string {
	if meta == nil || rowType == "" {
		return nil
	}
	def, ok := meta.GetRelationDef(sc.Relation)
	if !ok {
		return []string{fmt.Sprintf("%s: scope.relation %q not in metamodel", name, sc.Relation)}
	}
	if errs := CheckAmbiguousDirection(name+": scope", anchorType, sc.Relation, sc.Direction, meta); errs != nil {
		return errs
	}
	anchorSide, rowSide := def.From, def.To
	if sc.ResolvedDirection(anchorType, meta).IsIncoming() {
		anchorSide, rowSide = def.To, def.From
	}
	if !slices.Contains(anchorSide, anchorType) || !slices.Contains(rowSide, rowType) {
		return []string{fmt.Sprintf(
			"%s: scope.relation %q does not connect %q to %q %s (from: %s; to: %s)",
			name, sc.Relation, anchorType, rowType, sc.ResolvedDirection(anchorType, meta),
			strings.Join(def.From, ", "), strings.Join(def.To, ", "))}
	}
	return nil
}

// validateRootScope checks a gantt tab's `scope: root`. The gantt draws the
// anchor as its root, so the anchor type must be one of its sources and the
// parent side of a hierarchy relation; otherwise every anchor answers 404.
func validateRootScope(cfg *Config, meta *metamodel.Metamodel, name, anchorType string, tab PageTab) []string {
	if tab.Scope == nil || !tab.Scope.Root {
		return []string{name + ": a gantt tab on an entity page needs scope: root"}
	}
	g, ok := cfg.Gantts[tab.Gantt]
	if !ok {
		return nil // reported by validatePageTab
	}
	if _, ok := g.Sources[anchorType]; !ok {
		return []string{fmt.Sprintf("%s: gantt %q has no source for %q, so it cannot start at the page's entity",
			name, tab.Gantt, anchorType)}
	}
	if meta == nil {
		return nil
	}
	for _, rel := range g.Hierarchy {
		if def, ok := meta.GetRelationDef(rel); ok && slices.Contains(def.From, anchorType) {
			return nil
		}
	}
	return []string{fmt.Sprintf("%s: no hierarchy relation of gantt %q runs from %q, so the timeline "+
		"under the page's entity would always be empty", name, tab.Gantt, anchorType)}
}

// validatePageTab checks one tab. seen collects the tab ids of the page.
// anchorType is the page's entity_type, "" on a page without one.
func validatePageTab(cfg *Config, page, anchorType string, i int, tab PageTab, seen map[string]bool) []string {
	var errs []string
	name := fmt.Sprintf("%s.tabs[%s]", page, tab.ID)
	switch {
	case tab.ID == "":
		name = fmt.Sprintf("%s.tabs[%d]", page, i)
		errs = append(errs, name+": id is required")
	case !urlSegmentPattern.MatchString(tab.ID):
		name = fmt.Sprintf("%s.tabs[%d]", page, i)
		errs = append(errs, fmt.Sprintf("%s: invalid id %q (must match %s)", name, tab.ID, urlSegmentPattern))
	case seen[tab.ID]:
		errs = append(errs, name+": duplicate id")
	}
	seen[tab.ID] = true

	if strings.TrimSpace(tab.Label) == "" {
		errs = append(errs, name+": label is required")
	}
	errs = append(errs, validateIconName(tab.Icon, name)...)
	switch tab.destinationCount() {
	case 0:
		errs = append(errs, fmt.Sprintf("%s: names no view (set one of %s)", name, pageTabDestinations))
	case 1:
	default:
		errs = append(errs, fmt.Sprintf("%s: names more than one view (set one of %s)", name, pageTabDestinations))
	}
	for _, e := range navTargetErrors(tab.Destination(), cfg, anchorType) {
		errs = append(errs, name+": "+e)
	}
	return errs
}

// validatePageStatus checks that a `page:` entry with `status:` rules has a
// list to count: its page's first tab. label names the entry.
func validatePageStatus(nav NavigationEntry, label string, cfg *Config) []string {
	page, ok := cfg.Pages[nav.Page]
	if !ok {
		return nil // the unknown page is reported by navTargetErrors
	}
	if len(page.Tabs) == 0 || page.Tabs[0].List == "" {
		return []string{fmt.Sprintf(
			"navigation %q: status on a page entry needs the page's first tab to be a list "+
				"(pages[%s].tabs[0] is not)", label, nav.Page)}
	}
	return nil
}
