package dataentryconfig

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Sourcehaven-BV/rela/internal/metamodel"
)

// Space is a named entry point onto the one graph: its own navigation, an
// optional home, and the entity types its Create menu offers (TKT-GNKR5H).
//
// A space is not a security boundary. [Space.Permission] hides the space from
// the switcher and protects nothing: the lists and entities behind it stay
// reachable by URL under the normal ACL. See "The configuration is not a
// secret; the data is" in the root AGENTS.md.
type Space struct {
	// ID names the space in URLs and in API parameters. It must match
	// [spaceIDPattern] and be unique across spaces.
	ID string `yaml:"id" json:"id"`
	// Label is the name the switcher shows. Required.
	Label string `yaml:"label" json:"label"`
	// ShortLabel is optional compact wording for use alongside results from other spaces.
	ShortLabel string `yaml:"short_label,omitempty" json:"short_label,omitempty"`
	// PrimaryFor names the types whose cross-space links prefer this space.
	// Nil means no preferences. This grants no permissions.
	PrimaryFor []string `yaml:"primary_for,omitempty" json:"primary_for,omitempty"`
	// Icon is an optional glyph name, validated like a navigation entry icon.
	Icon string `yaml:"icon,omitempty" json:"icon,omitempty"`

	// Permission optionally hides the space from the switcher for principals
	// who do not hold the named global ACL permission. It has the semantics
	// of [NavigationEntry.Permission]: a UX filter for tidiness, not
	// concealment and not access control.
	Permission string `yaml:"permission,omitempty" json:"permission,omitempty"`

	// Home is the page the space opens on: one navigation destination, never
	// a group, an action or an entry with `status:` or `open:`. When absent,
	// the space opens on the first destination in its navigation that the
	// principal can see.
	//
	// Nil: accepted, means "no explicit home".
	Home *NavigationEntry `yaml:"home,omitempty" json:"home,omitempty"`

	// Create lists the entity types the space's Create menu offers, in order.
	Create []string `yaml:"create,omitempty" json:"create,omitempty"`

	// AfterCreate says where the UI goes after a create from the space's
	// Create menu or a sidebar group's "+": [SpaceAfterCreateOpen] (the
	// default, also when empty) opens the new entity, [SpaceAfterCreateStay]
	// keeps the current page. A UI choice only; it authorizes nothing.
	AfterCreate string `yaml:"after_create,omitempty" json:"after_create,omitempty"`

	// QuickCreate lists the quick actions of the space's sidebar: create
	// actions a phone shows as a "+" on its Home tab. Each type must also be
	// in Create, and there are at most [QuickCreateMax]. Nil: accepted,
	// means none.
	QuickCreate []QuickCreate `yaml:"quick_create,omitempty" json:"quick_create,omitempty"`

	// Navigation is the space's sidebar, with the same shape and validation
	// as the top-level `navigation:`.
	Navigation []NavigationEntry `yaml:"navigation,omitempty" json:"navigation,omitempty"`

	// Builtins hides or gates the built-in sidebar rows in this space. Nil:
	// accepted, means every row is shown. See [BuiltinConfig].
	Builtins Builtins `yaml:"builtins,omitempty" json:"builtins,omitempty"`

	// EntityPanels hides built-in panels of an entity page opened in this
	// space, on top of the top-level `entity_panels:`. Its zero value hides
	// nothing. See [EntityPanelsConfig].
	EntityPanels EntityPanelsConfig `yaml:"entity_panels,omitempty" json:"entity_panels,omitzero"`
}

// QuickCreate is one quick action of a space: create an entity of Type.
type QuickCreate struct {
	// Type is an entity type of the space's `create:`. Required.
	Type string `yaml:"type" json:"type"`
	// Label is the action's text, such as "Nieuwe taak". Plain text. Empty:
	// "New" and the type's label, in the interface language.
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
}

// Values for [Space.AfterCreate].
const (
	SpaceAfterCreateOpen = "open"
	SpaceAfterCreateStay = "stay"
)

// QuickCreateMax is the most quick actions a space may have, as many as a
// phone shows.
const QuickCreateMax = 3

// spaceIDPattern is the shape of [Space.ID]: short, lowercase and safe as a
// URL path segment and as a nav status key prefix (it cannot contain ':').
var spaceIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// NavTree is one navigation tree of a config: the top-level `navigation:`
// (Space "") or the navigation of one space.
type NavTree struct {
	Space   string
	Entries []NavigationEntry
}

// NavigationTrees returns every navigation tree in the config: the top-level
// navigation first, then each space's in config order. Code that walks the
// navigation walks every tree through this, so a space's entries are never
// skipped by a check the top-level entries get.
func NavigationTrees(cfg *Config) []NavTree {
	if cfg == nil {
		return nil
	}
	trees := make([]NavTree, 0, 1+len(cfg.Spaces))
	trees = append(trees, NavTree{Entries: cfg.Navigation})
	for _, sp := range cfg.Spaces {
		trees = append(trees, NavTree{Space: sp.ID, Entries: sp.Navigation})
	}
	return trees
}

// HasSpaces reports whether the config declares `spaces:`. Without it the
// top-level `navigation:` is the only navigation.
func (c *Config) HasSpaces() bool {
	return c != nil && len(c.Spaces) > 0
}

// validateSpaces checks `spaces:`. The navigation inside each space is
// checked by validateNavigation, which walks every [NavigationTrees] tree.
func validateSpaces(cfg *Config, meta *metamodel.Metamodel) []string {
	if !cfg.HasSpaces() {
		return nil
	}
	var errs []string
	if len(cfg.Navigation) > 0 {
		errs = append(errs, "navigation and spaces are both set: move the top-level navigation into a space "+
			"(with spaces:, each space has its own navigation:)")
	}

	primary := map[string]string{}
	seen := make(map[string]bool, len(cfg.Spaces))
	for i, sp := range cfg.Spaces {
		name := fmt.Sprintf("spaces[%s]", sp.ID)
		switch {
		case sp.ID == "":
			errs = append(errs, fmt.Sprintf("spaces[%d]: id is required", i))
			name = fmt.Sprintf("spaces[%d]", i)
		case !spaceIDPattern.MatchString(sp.ID):
			errs = append(errs, fmt.Sprintf("spaces[%d]: invalid id %q (must match %s)", i, sp.ID, spaceIDPattern))
			name = fmt.Sprintf("spaces[%d]", i)
		case seen[sp.ID]:
			errs = append(errs, name+": duplicate id")
		}
		seen[sp.ID] = true
		for _, typ := range sp.PrimaryFor {
			if meta != nil {
				if _, ok := meta.GetEntityDef(typ); !ok {
					errs = append(errs, fmt.Sprintf("%s.primary_for: unknown entity type %q", name, typ))
				}
			}
			if prev, ok := primary[typ]; ok {
				errs = append(errs, fmt.Sprintf("%s.primary_for: %q already assigned to space %q", name, typ, prev))
			}
			primary[typ] = sp.ID
		}

		if strings.TrimSpace(sp.Label) == "" {
			errs = append(errs, name+": label is required")
		}
		errs = append(errs, validateIconName(sp.Icon, name)...)
		errs = append(errs, validateSpaceCreate(sp, name, meta)...)
		errs = append(errs, validateSpaceAfterCreate(sp, name)...)
		errs = append(errs, validateSpaceQuickCreate(sp, name, meta)...)
		if sp.Home != nil {
			errs = append(errs, validateSpaceHome(*sp.Home, name+".home", cfg)...)
		}
	}
	return errs
}

// validateSpaceCreate checks that each `create:` type exists in the metamodel.
func validateSpaceCreate(sp Space, name string, meta *metamodel.Metamodel) []string {
	var errs []string
	listed := make(map[string]bool, len(sp.Create))
	for _, typ := range sp.Create {
		if meta != nil {
			if _, ok := meta.GetEntityDef(typ); !ok {
				errs = append(errs, fmt.Sprintf("%s.create: unknown entity type %q", name, typ))
			}
		}
		if listed[typ] {
			errs = append(errs, fmt.Sprintf("%s.create: entity type %q is listed twice", name, typ))
		}
		listed[typ] = true
	}
	return errs
}

// validateSpaceAfterCreate checks that `after_create:` is empty, "open" or
// "stay".
func validateSpaceAfterCreate(sp Space, name string) []string {
	switch sp.AfterCreate {
	case "", SpaceAfterCreateOpen, SpaceAfterCreateStay:
		return nil
	}
	return []string{fmt.Sprintf("%s.after_create: unknown value %q (want %q or %q)",
		name, sp.AfterCreate, SpaceAfterCreateOpen, SpaceAfterCreateStay)}
}

// validateSpaceQuickCreate checks `quick_create:`: at most [QuickCreateMax]
// entries, each naming a type of the space's `create:` once. Aliases
// resolve on both sides, as the sidebar resolves them.
func validateSpaceQuickCreate(sp Space, name string, meta *metamodel.Metamodel) []string {
	if len(sp.QuickCreate) == 0 {
		return nil
	}
	resolve := func(t string) string {
		if meta != nil {
			return meta.ResolveAlias(t)
		}
		return t
	}
	var errs []string
	if len(sp.QuickCreate) > QuickCreateMax {
		errs = append(errs, fmt.Sprintf("%s.quick_create: %d entries (at most %d)", name, len(sp.QuickCreate), QuickCreateMax))
	}
	created := make(map[string]bool, len(sp.Create))
	for _, typ := range sp.Create {
		created[resolve(typ)] = true
	}
	seen := make(map[string]bool, len(sp.QuickCreate))
	for i, q := range sp.QuickCreate {
		typ := resolve(q.Type)
		switch {
		case q.Type == "":
			errs = append(errs, fmt.Sprintf("%s.quick_create[%d]: type is required", name, i))
		case !created[typ]:
			errs = append(errs, fmt.Sprintf("%s.quick_create[%d]: type %q is not in the space's create:", name, i, q.Type))
		case seen[typ]:
			errs = append(errs, fmt.Sprintf("%s.quick_create[%d]: type %q is listed twice", name, i, q.Type))
		}
		seen[typ] = true
	}
	return errs
}

// validateSpaceHome checks a space's `home:`. It must name exactly the kind of
// target a sidebar item links to, so the SPA can derive its URL the same way.
func validateSpaceHome(home NavigationEntry, name string, cfg *Config) []string {
	if home.IsGroup() {
		return []string{name + ": must be a destination, not a group"}
	}
	var errs []string
	if home.Action != "" {
		errs = append(errs, name+": an action is not a destination (use a list, kanban, calendar, gantt, "+
			"document, page, dashboard, search or settings)")
	} else if !home.isDestination() {
		errs = append(errs, name+": names no destination (set one of list, kanban, calendar, gantt, "+
			"document, page, dashboard, search or settings)")
	}
	if len(home.Status) > 0 {
		errs = append(errs, name+": status is not supported (a home is not a sidebar row)")
	}
	if home.ItemsFrom != nil {
		errs = append(errs, name+": items_from is not supported (it fills a navigation group)")
	}
	if home.Open != "" {
		errs = append(errs, name+": open is not supported (a home always opens as a page)")
	}
	if home.Weight != "" {
		errs = append(errs, name+": weight is not supported (the home is the Home tab already)")
	}
	if home.Permission != "" {
		errs = append(errs, name+": permission is not supported (set permission on the space instead)")
	}
	for _, e := range navTargetErrors(home, cfg, "") {
		errs = append(errs, name+": "+e)
	}
	return errs
}

// isDestination reports whether the entry links to a page.
func (n NavigationEntry) isDestination() bool {
	return n.List != "" || n.Kanban != "" || n.Calendar != "" || n.Gantt != "" || n.Sankey != "" ||
		n.Document != "" || n.Page != "" || n.Dashboard.IsSet() || n.Search || n.Settings || n.Analysis
}
