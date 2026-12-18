// Package uiconf is the part of app.yaml a web UI reads, for code
// outside rela (DEC-QN21QLD). [Config] is an opaque handle on the parsed
// file with only the reads the UI needs; the section types are aliases of
// rela's own, so the UI and the server parse one definition. rela keeps the
// parser and the validation entry point.
package uiconf

import (
	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig"
)

// ConfigFile is the name of the data-entry configuration file.
const ConfigFile = dataentryconfig.ConfigFile

// Limits on the account page text that the shell boot enforces again.
const (
	MaxAccountContactRunes  = dataentryconfig.MaxAccountContactRunes
	MaxAccountPageTextRunes = dataentryconfig.MaxAccountPageTextRunes
)

type (
	// AppConfig is the `app:` block.
	AppConfig = dataentryconfig.AppConfig
	// AccountConfig is the `account:` block.
	AccountConfig = dataentryconfig.AccountConfig
	// PaletteConfig is a color palette.
	PaletteConfig = dataentryconfig.PaletteConfig
	// UserDefaults are the create-form defaults saved on the settings page.
	UserDefaults = dataentryconfig.UserDefaults
	// DefaultOverride is one per-type entry of [UserDefaults].
	DefaultOverride = dataentryconfig.DefaultOverride
	// ThemeManifest is the manifest of an exported theme package.
	ThemeManifest = dataentryconfig.ThemeManifest
	// UISection is the raw `ui.<name>:` block one UI owns.
	UISection = dataentryconfig.UISection
	// Calendar is one entry of `calendars:`.
	Calendar = dataentryconfig.Calendar
	// CalendarSource is one source of a [Calendar].
	CalendarSource = dataentryconfig.CalendarSource
	// Gantt is one entry of `gantts:`.
	Gantt = dataentryconfig.Gantt
	// Kanban is a configured board.
	Kanban = dataentryconfig.Kanban
	// FilterControl is a filter a list or board offers its reader.
	FilterControl = dataentryconfig.FilterControl
	// Direction is the direction of a relation, seen from an entity.
	Direction = dataentryconfig.Direction
	// Grid is one entry of `grids:`.
	Grid = dataentryconfig.Grid
	// Sankey is one entry of `sankeys:`.
	Sankey = dataentryconfig.Sankey
	// Page is one entry of `pages:`.
	Page = dataentryconfig.Page
	// KanbanCardField is one field on a kanban card.
	KanbanCardField = dataentryconfig.KanbanCardField
	// ListColumn is one column of a list.
	ListColumn = dataentryconfig.ListColumn
	// SortSpec is a sort order of a list or view.
	SortSpec = dataentryconfig.SortSpec
	// CalendarEvent is the event shape of a [CalendarSource].
	CalendarEvent = dataentryconfig.CalendarEvent
	// DashboardCard is one card of a dashboard.
	DashboardCard = dataentryconfig.DashboardCard
	// DocumentConfig is one entry of `documents:`.
	DocumentConfig = dataentryconfig.DocumentConfig
	// GanttSource is one source of a [Gantt].
	GanttSource = dataentryconfig.GanttSource
	// List is one entry of `lists:`.
	List = dataentryconfig.List
	// PageHeader is the header of a [Page].
	PageHeader = dataentryconfig.PageHeader
	// PageTabScope narrows a page tab's list to the page's entity.
	PageTabScope = dataentryconfig.PageTabScope
	// NavigationEntry is one entry of `navigation:` or of a space's
	// navigation.
	NavigationEntry = dataentryconfig.NavigationEntry
	// AppPages are the navigation entry kinds that link to one of rela's
	// own pages.
	AppPages = dataentryconfig.AppPages
	// NavPlacement says where a navigation entry's view appears and how
	// much it weighs.
	NavPlacement = dataentryconfig.NavPlacement
	// Space is one entry of `spaces:`.
	Space = dataentryconfig.Space
	// ListGroupBy is the `group_by:` block of a list.
	ListGroupBy = dataentryconfig.ListGroupBy
	// ListGroup is one group of a [ListGroupBy].
	ListGroup = dataentryconfig.ListGroup
	// Form is one entry of `forms:`.
	Form = dataentryconfig.Form
	// FormField is one field of a [Form].
	FormField = dataentryconfig.FormField
	// FormStep groups fields and relations behind one visibility condition.
	FormStep = dataentryconfig.FormStep
	// FormRelation describes a link offered by a form.
	FormRelation = dataentryconfig.FormRelation
	// ChannelPresentation is one entry of `channels:`.
	ChannelPresentation = dataentryconfig.ChannelPresentation
	// Query is one entry of `queries:`: a named selection rela applies on
	// the read.
	Query = dataentryconfig.Query
	// QueryParam is one declared parameter of a [Query].
	QueryParam = dataentryconfig.QueryParam
	// QueryAnchor is one relation a [Query] may be narrowed by.
	QueryAnchor = dataentryconfig.QueryAnchor
	// DashboardRef names a dashboard: [DefaultDashboard] or an entry of
	// `dashboards:`.
	DashboardRef = dataentryconfig.DashboardRef
)

// Values of the Open and Weight fields of a [NavPlacement].
const (
	NavOpenPage   = dataentryconfig.NavOpenPage
	NavOpenFlyout = dataentryconfig.NavOpenFlyout
	NavWeightMain = dataentryconfig.NavWeightMain
)

// Bucketing schemes of a date [ListGroupBy].
const (
	BucketsRelative      = dataentryconfig.BucketsRelative
	BucketsRelativeWeeks = dataentryconfig.BucketsRelativeWeeks
)

// Values the Kind method of a [QueryParam] gives.
const (
	QueryParamProperty   = dataentryconfig.QueryParamProperty
	QueryParamMark       = dataentryconfig.QueryParamMark
	QueryParamQueryScope = dataentryconfig.QueryParamQueryScope
	QueryParamRelation   = dataentryconfig.QueryParamRelation
)

// DefaultDashboard refers to the default dashboard.
const DefaultDashboard = dataentryconfig.DefaultDashboard

// UIValidator checks the `ui.<name>:` block of the UI that registered it.
// sec is zero when the file has none; cfg is the whole file. It returns one
// message per problem, each starting with a path relative to the block,
// such as "quick_entry: form is required", or with ":" for the block
// itself; see [RegisterUI].
type UIValidator func(sec UISection, cfg *Config) []string

// RegisterUI links the UI called name into this build, so rela runs v on
// `ui.<name>:` when it validates app.yaml and prefixes each message
// with "ui.<name>". Blocks of other names are kept but not checked. Call
// it once, from an init function. It panics on a name that does not match
// ^[a-z][a-z0-9-]{0,31}$, a nil v, or a second call.
//
// Nil: rejected, because a nil check would let the UI's block through.
func RegisterUI(name string, v UIValidator) {
	if v == nil {
		dataentryconfig.RegisterUI(name, nil)
		return
	}
	dataentryconfig.RegisterUI(name, func(sec UISection, cfg *dataentryconfig.Config) []string {
		return v(sec, New(cfg))
	})
}

// RegisterLayoutUI works like [RegisterUI] and allows Configure to edit
// area fields in screens.*.layout and groups.* under this UI. The validator
// must check area ids, destinations, spans and presentations on save.
//
// Nil: rejected, as for [RegisterUI].
func RegisterLayoutUI(name string, v UIValidator) {
	if v == nil {
		dataentryconfig.RegisterLayoutUI(name, nil)
		return
	}
	dataentryconfig.RegisterLayoutUI(name, func(sec UISection, cfg *dataentryconfig.Config) []string {
		return v(sec, New(cfg))
	})
}

// LayoutUI returns the name registered with [RegisterLayoutUI], or an
// empty string when the linked UI does not opt in to editable layouts.
func LayoutUI() string { return dataentryconfig.LayoutUI() }

// UIMessagePath puts the path of `ui.<name>:` before msg, a message
// relative to that block, by the rule [RegisterUI] applies.
func UIMessagePath(name, msg string) string { return dataentryconfig.UIMessagePath(name, msg) }

// Source is what a [Config] reads. rela's parsed app.yaml
// implements it.
type Source interface {
	AppSection() AppConfig
	AccountSection() *AccountConfig
	PaletteSection() *PaletteConfig
	UISection(name string) UISection
	FormEntityType(name string) (entityType string, ok bool)
	ListAssign(name string) (entityType string, hasAssign, ok bool)
	ActionKeys() map[string]string
	QuerySection() map[string]Query
	ViewEntityType(kind, id string) (string, bool)
}

// Config is the parsed app.yaml, as a web UI sees it. Its zero
// value is a file with no sections.
type Config struct {
	src Source
}

// New returns the Config that reads src.
//
// Nil: accepted, and gives the zero Config.
func New(src Source) *Config { return &Config{src: src} }

// UnmarshalYAML decodes an app.yaml document, without validating it.
func (c *Config) UnmarshalYAML(node *yaml.Node) error {
	var cfg dataentryconfig.Config
	if err := node.Decode(&cfg); err != nil {
		return err
	}
	c.src = &cfg
	return nil
}

// App is the `app:` block.
func (c *Config) App() AppConfig {
	if c == nil || c.src == nil {
		return AppConfig{}
	}
	return c.src.AppSection()
}

// Account is the `account:` block. Nil: when the file has none.
func (c *Config) Account() *AccountConfig {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.AccountSection()
}

// Palette is the `palette:` block. Nil: when the file has none.
func (c *Config) Palette() *PaletteConfig {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.PaletteSection()
}

// UI is the raw `ui.<name>:` block when name is the UI this build links
// (see [RegisterUI]), so the block passed its checks; zero otherwise.
func (c *Config) UI(name string) UISection {
	if c == nil || c.src == nil {
		return UISection{}
	}
	return c.src.UISection(name)
}

// FormEntityType is the entity type the named form creates, and whether
// the form exists.
func (c *Config) FormEntityType(name string) (entityType string, ok bool) {
	if c == nil || c.src == nil {
		return "", false
	}
	return c.src.FormEntityType(name)
}

// ListAssign is the entity type of the named list, whether it has an
// `assign:` block, and whether the list exists.
func (c *Config) ListAssign(name string) (entityType string, hasAssign, ok bool) {
	if c == nil || c.src == nil {
		return "", false, false
	}
	return c.src.ListAssign(name)
}

// ViewEntityType is the entity type of configured view id of kind ("list",
// "kanban", "dashboard" or "gantt"), and whether it exists. A dashboard
// and a gantt have no single entity type: theirs is "".
func (c *Config) ViewEntityType(kind, id string) (string, bool) {
	if c == nil || c.src == nil {
		return "", false
	}
	return c.src.ViewEntityType(kind, id)
}

// ActionKeys maps each action id to its keyboard key.
func (c *Config) ActionKeys() map[string]string {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.ActionKeys()
}

// Queries is the `queries:` block: the named selections an app reads at
// /api/v1/_queries/{id}/rows, or with `query_id` on the read of the type when
// the query has one. The map is shared; callers must not change it.
func (c *Config) Queries() map[string]Query {
	if c == nil || c.src == nil {
		return nil
	}
	return c.src.QuerySection()
}

// UnknownKeysIn reports the keys of m under prefix that valid lacks.
func UnknownKeysIn(prefix string, m map[string]any, valid []string) []string {
	return dataentryconfig.UnknownKeysIn(prefix, m, valid)
}

// UnknownKeysInList reports, for each map in the list v, the keys valid
// lacks.
func UnknownKeysInList(prefix string, v any, valid []string) []string {
	return dataentryconfig.UnknownKeysInList(prefix, v, valid)
}

// ValidAccountLink reports whether s is a link the account page may show.
func ValidAccountLink(s string) bool { return dataentryconfig.ValidAccountLink(s) }

// ValidContactEmail reports whether s is a contact address the account page
// may show.
func ValidContactEmail(s string) bool { return dataentryconfig.ValidContactEmail(s) }

// ValidateThemeManifest checks an imported theme manifest.
func ValidateThemeManifest(m *ThemeManifest) error { return dataentryconfig.ValidateThemeManifest(m) }
