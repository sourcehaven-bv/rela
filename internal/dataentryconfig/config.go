// Package dataentryconfig contains the configuration types and validation logic
// for the data-entry web application. This package is separated from the main
// httpapi package so that the CLI can import config/validation without pulling
// in the full web application layer (the markdown renderer, templates, git, etc.).
package dataentryconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Sourcehaven-BV/rela/internal/dataentryconfig/icondefs"
	"github.com/Sourcehaven-BV/rela/internal/git"
	"github.com/Sourcehaven-BV/rela/internal/metamodel"
	"github.com/Sourcehaven-BV/rela/internal/yamlscalar"

	"github.com/Sourcehaven-BV/rela/pkg/uihost/viewconfig"
)

// ConfigFile is the conventional filename for data-entry configuration within a rela project.
const ConfigFile = "app.yaml"

// UserPaletteKey is the state-store key of the palette saved on the Settings
// page, layered over the `palette:` of [ConfigFile] (see [ResolvePalette]).
const UserPaletteKey = "palette.yaml"

// Widget type constants for form fields.
const (
	WidgetText        = "text"
	WidgetSelect      = "select"
	WidgetMultiSelect = "multi-select"
	WidgetCheckbox    = "checkbox"
	WidgetTextarea    = "textarea"
	WidgetNumber      = "number"
	WidgetDate        = "date"
	WidgetDatetime    = "datetime"
	WidgetRrule       = "rrule"
	// WidgetFile is registered by the SPA (frontend/src/widgets/registry.ts)
	// but had no Go constant until TKT-3R7RF3 needed to name it in the section
	// field widget table. Note metamodel.ResolveWidgetFromType has no `file`
	// case and resolves a file property to "text" — a real divergence from the
	// SPA's defaultWidgetFor, documented at sectionFieldWidgetTypes.
	WidgetFile  = "file"
	WidgetCards = "cards" // card-based UI for relations with properties
	// WidgetExternalRef is the read-only display of an external ref
	// (TKT-SM20FG). It never writes: refs change only through sync.
	WidgetExternalRef = "external-ref"
	// WidgetURL renders a string as a link in display mode and a URL input
	// in edit mode (TKT-0101IO4). It is the default for a string property
	// with `display: {link: true}`.
	WidgetURL  = "url"
	WidgetRows = "rows"
)

// Direction represents the edge direction for relation columns and form relations.
type Direction string

// Relation direction constants.
const (
	DirectionIncoming Direction = "incoming"
	DirectionOutgoing Direction = "outgoing"
)

// UnmarshalYAML validates the direction value during YAML parsing.
func (d *Direction) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	switch s {
	case "":
		// A written-but-empty `direction: ""` (or a bare `direction:`) is NOT
		// the same as an absent key. Absent means "infer from the metamodel";
		// collapsing an empty value to outgoing here would let a config walk
		// straight past the ambiguity check that makes a self-referencing
		// relation an error. Leave it empty so the single inference rule in
		// InferDirection owns the decision.
		*d = ""
	case "outgoing":
		*d = DirectionOutgoing
	case "incoming":
		*d = DirectionIncoming
	default:
		return fmt.Errorf("invalid direction %q (must be 'outgoing' or 'incoming')", s)
	}
	return nil
}

// IsIncoming returns true if the direction is incoming.
func (d Direction) IsIncoming() bool {
	return d == DirectionIncoming
}

// Config is the top-level configuration for a data entry application.
//
// Its fields mirror the top-level keys of app.yaml. Keys that belong together
// sit in an inline group; a new key joins the group it fits.
type Config struct {
	Version  string      `yaml:"version"`
	App      AppConfig   `yaml:"app"`
	Git      *git.Config `yaml:"git,omitempty"`
	Branding `yaml:",inline"`
	Forms    map[string]Form `yaml:"forms"`
	Lists    map[string]List `yaml:"lists"`
	// Queries are named, server-owned selections apps read by name.
	Queries          map[string]Query `yaml:"queries,omitempty" json:"-"`
	ViewCatalog      `yaml:",inline"`
	Publications     `yaml:",inline"`
	DashboardSet     `yaml:",inline"`
	Operations       `yaml:",inline"`
	NavigationConfig `yaml:",inline"`

	NextActionConfig `yaml:",inline"`

	PersonalConfig `yaml:",inline"`

	// PageChrome holds `header_buttons:`, `list_buttons:` and
	// `entity_panels:`, which hide built-in buttons and panels. Inline: the
	// keys sit at the top level of the file.
	PageChrome `yaml:",inline"`

	// Channels presents the message types of realtime.yaml, keyed by
	// channel type. Nil: accepted, means every message type is presented
	// by its realtime.yaml labels, required properties first. See
	// [ChannelPresentation].
	Channels map[string]ChannelPresentation `yaml:"channels,omitempty" json:"channels,omitempty"`

	// UI maps a UI name to the `ui.<name>:` block that UI owns, such as
	// `ui.deck:`. rela keeps each block raw and never serves it; see
	// [UISection] and [RegisterUI].
	UI UISections `yaml:"ui,omitempty" json:"-"`
}

// Branding holds the colors of the app: the palette, and the color of each
// property value. It is embedded inline in [Config], so its keys sit at the top
// level of the file.
type Branding struct {
	Palette *PaletteConfig               `yaml:"palette,omitempty"`
	Styles  map[string]map[string]string `yaml:"styles"`
}

// ViewCatalog holds the views of entities other than lists, keyed by view name,
// and the page settings of each entity type. It is embedded inline in [Config],
// so its keys sit at the top level of the file.
type ViewCatalog struct {
	Views       map[string]ViewConfig       `yaml:"views"`
	EntityViews map[string]EntityViewConfig `yaml:"entity_views,omitempty" json:"entity_views,omitempty"`
	Kanbans     map[string]Kanban           `yaml:"kanbans"`
	Calendars   map[string]Calendar         `yaml:"calendars,omitempty" json:"calendars,omitempty"`
	Gantts      map[string]Gantt            `yaml:"gantts,omitempty" json:"gantts,omitempty"`
	Sankeys     map[string]Sankey           `yaml:"sankeys,omitempty" json:"sankeys,omitempty"`
	Grids       map[string]Grid             `yaml:"grids,omitempty" json:"grids,omitempty"`
}

// Publications holds what leaves the app in another format: rendered documents,
// calendar feeds and CalDAV collections. It is embedded inline in [Config], so
// its keys sit at the top level of the file.
type Publications struct {
	Documents map[string]DocumentConfig `yaml:"documents,omitempty"`
	Feeds     map[string]Feed           `yaml:"feeds,omitempty" json:"feeds,omitempty"`
	CalDAV    CalDAVConfig              `yaml:"caldav,omitempty" json:"caldav,omitzero"`
}

// DashboardSet holds the default dashboard and the named ones. It is embedded
// inline in [Config], so its keys sit at the top level of the file.
type DashboardSet struct {
	Dashboard *DashboardConfig `yaml:"dashboard,omitempty"`
	// Dashboards are named dashboards, each the shape of Dashboard, reached
	// by `dashboard: <name>` and at /dashboard/<name>. Dashboard stays the
	// default dashboard; the two coexist. The name "default" is reserved.
	Dashboards map[string]DashboardConfig `yaml:"dashboards,omitempty" json:"dashboards,omitempty"`
}

// Operations holds what the app can run, keyed by id: shell commands, actions
// and inbound webhooks. It is embedded inline in [Config], so its keys sit at the
// top level of the file.
type Operations struct {
	Commands map[string]CommandConfig `yaml:"commands,omitempty"`
	Actions  map[string]Action        `yaml:"actions,omitempty"`
	Webhooks map[string]Webhook       `yaml:"webhooks,omitempty" json:"webhooks,omitempty"`
}

// NavigationConfig holds how a user reaches the views: the sidebar, or the
// spaces that each have one, the built-in rows, and the tabbed pages. It is
// embedded inline in [Config], so its keys sit at the top level of the file.
type NavigationConfig struct {
	Navigation []NavigationEntry `yaml:"navigation"`

	// Spaces are named entry points, each with its own navigation, home and
	// Create menu; list order is switcher order. Mutually exclusive with a
	// non-empty Navigation. See [Space].
	Spaces []Space `yaml:"spaces,omitempty" json:"spaces,omitempty"`

	// Builtins hides or gates the built-in sidebar rows (Search, Inbox, Flow
	// tasks, Flow runs, Analysis) of the top-level sidebar. Mutually
	// exclusive with Spaces, which set [Space.Builtins]. Nil: accepted,
	// means every row is shown. See [BuiltinConfig].
	Builtins Builtins `yaml:"builtins,omitempty" json:"builtins,omitempty"`

	// Pages are tabbed screens, keyed by page id, that a `page:` navigation
	// entry links to. See [Page].
	Pages map[string]Page `yaml:"pages,omitempty" json:"pages,omitempty"`
}

// NextActionConfig holds the next-action suggestions: their priorities, their
// sources, and the surfaces that show them. It is embedded inline in [Config],
// so its keys sit at the top level of the file.
type NextActionConfig struct {
	// NextActionBands is the operator's ordered priority vocabulary; list
	// order IS priority order, highest first. See nextaction.go.
	NextActionBands []NextActionBand `yaml:"next_action_bands,omitempty" json:"next_action_bands,omitempty"`
	// NextActions are the suggestion sources, keyed by source id. The id is
	// half the suggestion key and the unit of muting, so it is stable
	// operator-facing vocabulary, not an implementation detail.
	NextActions map[string]NextActionSource `yaml:"next_actions,omitempty" json:"next_actions,omitempty"`
	// NextActionSurfaces switches suggestions on or off per surface kind.
	// Nil: accepted, means the defaults of [Config.NextActionsEnabled].
	NextActionSurfaces map[NextActionSurface]bool `yaml:"next_action_surfaces,omitempty" json:"next_action_surfaces,omitempty"`
}

// PersonalConfig holds what the UI offers a user around their own account: the
// account menu, their piles, and the buttons that link them to an entity. It is
// embedded inline in [Config], so its keys sit at the top level of the file.
type PersonalConfig struct {
	// Account configures the SPA's account menu. Nil: accepted, means no
	// account links and no avatar. See [AccountConfig].
	Account *AccountConfig `yaml:"account,omitempty" json:"account,omitempty"`

	// Piles configures what a pile panel offers. Nil: accepted, means piles
	// offer no actions and every registered transform. See [PilesConfig].
	Piles *PilesConfig `yaml:"piles,omitempty" json:"piles,omitempty"`

	// RelationToggles are entity page buttons that link the current user
	// to the entity, keyed by name. See [RelationToggle].
	RelationToggles map[string]RelationToggle `yaml:"relation_toggles,omitempty" json:"relation_toggles,omitempty"`
}

// EntityViewConfig declares UX bindings for a metamodel entity type. An
// entity's page shows the view whose entry.type is the type, not a named view.
// DetailView is a removed key: the views-by-entity-type migration strips it
// on every config load, so it is always empty here.
type EntityViewConfig struct {
	DetailView string `yaml:"detail_view,omitempty" json:"detail_view,omitempty"`

	// Duplicate narrows what a duplicate of this type carries over
	// (TKT-Z8K2FS). Nil means every property the caller can see carries.
	Duplicate *DuplicateConfig `yaml:"duplicate,omitempty" json:"duplicate,omitempty"`

	// MentionedByPanel switches the built-in "Mentioned by" panel on this
	// type's entity page (TKT-HF0D5W). Nil means shown. The panel also steps
	// aside when the type's view collects backlinks itself through a
	// `mentioned_by` traverse step, so the backlinks never show twice.
	MentionedByPanel *bool `yaml:"mentioned_by_panel,omitempty" json:"mentioned_by_panel,omitempty"`

	// MentionedByHideID leaves the entity ID off the rows of the built-in
	// "Mentioned by" panel. False keeps the ID, as before. Presentation only:
	// the ID is still in the link and the API.
	MentionedByHideID bool `yaml:"mentioned_by_hide_id,omitempty" json:"mentioned_by_hide_id,omitempty"`

	// ChangeLog shapes the change log on this type's entity page
	// (TKT-60J7BMC).
	ChangeLog *viewconfig.ChangeLog `yaml:"change_log,omitempty" json:"change_log,omitempty"`
}

// DuplicateConfig narrows what the Duplicate affordance copies from a source
// entity into the prefilled create form.
//
// It declares only WHICH properties carry. It is not an opt-in switch: the
// Duplicate button is offered wherever the principal may create the type and a
// create form resolves, so a type with no block still duplicates — it just
// carries everything visible.
//
// Two categories are excluded regardless of this config, because carrying them
// produces a broken copy rather than a narrower one: `file` properties (their
// bytes live under the SOURCE's id, so the value would be a dangling path) and
// state-machine properties (a create is an entry, not a transition — see
// applyCreateLock in internal/httpapi).
//
// Nil: accepted — a nil *DuplicateConfig means "carry every visible property".
type DuplicateConfig struct {
	// Properties is the allowlist of property names to carry. Absent means
	// all visible properties; an EMPTY list is refused at load rather than
	// treated as "none", so there is only one spelling of "carry nothing"
	// (there isn't one — omit the type from the duplicate flow instead).
	//
	// It narrows PROPERTIES only. The markdown body always carries, and no
	// setting excludes it — the user clears it in the create form if they do
	// not want it. Worth stating because an operator writing an allowlist can
	// reasonably read it as covering the whole record.
	Properties []string `yaml:"properties,omitempty" json:"properties,omitempty"`
}

// CarriesProperty reports whether a property carries onto a duplicate.
//
// Only the NIL receiver means "carry everything". A present block always has a
// non-empty allowlist, because [validateEntityDuplicate] refuses an empty
// `properties:` at load — absence of the block is the single spelling of the
// default, and treating an empty list as a second spelling here would quietly
// re-admit the state that validation exists to make unreachable.
//
// Nil receiver: accepted, returns true — so a caller can ask without a nil
// check.
func (d *DuplicateConfig) CarriesProperty(name string) bool {
	if d == nil {
		return true
	}
	return slices.Contains(d.Properties, name)
}

// Action defines an operation that can be triggered from the UI.
//
// An action has either a declarative property mutation (Set) or a Lua script
// (Script), but not both. When referenced by a list's Actions field, the
// action is available as a keyboard-driven bulk operation on selected rows.
// When referenced by a navigation entry, it appears as a sidebar button, and
// by a list's ToolbarActions, as a button in the list header. With
// AvailableOn set, it appears on matching entity detail pages instead.
type Action struct {
	Description string            `yaml:"description,omitempty" json:"description,omitempty"`
	Script      string            `yaml:"script,omitempty" json:"script,omitempty"`
	Params      map[string]string `yaml:"params,omitempty" json:"params,omitempty"`
	Label       string            `yaml:"label,omitempty" json:"label,omitempty"`
	Key         string            `yaml:"key,omitempty" json:"key,omitempty"`
	Confirm     ActionConfirm     `yaml:"confirm,omitempty" json:"confirm,omitzero"`
	Set         map[string]string `yaml:"set,omitempty" json:"set,omitempty"`
	// Assign names a list whose `assign:` the action applies to the selected
	// rows, as a drop on that list's sidebar entry does. A third mode beside
	// Set and Script, exclusive with both.
	Assign string `yaml:"assign,omitempty" json:"assign,omitempty"`

	// LLM makes this a declarative LLM action (TKT-4USH1HO), the third mode
	// next to Set and Script. It requires AvailableOn with one entity type
	// and a Permission. See [LLMAction]. Only `batch` is serialized, so the SPA
	// knows to send all selected rows of a batch action in one request.
	LLM *LLMAction `yaml:"llm,omitempty" json:"llm,omitempty"`

	// AvailableOn offers the action on entity detail pages (TKT-VVS16W). Nil
	// means no detail page, which is the behavior before the key existed.
	//
	// Setting it makes the action ENTITY-BOUND: every invocation must name a
	// readable entity at an explicit address, and that entity must match the
	// scope, When and Permission. Referencing such an action from a list, a
	// navigation entry or a next-action offer is therefore a config error
	// (validateActions): none of those sends an address that can pass.
	//
	// AvailableOn, When and Permission are not serialized: the server decides
	// visibility and publishes the verdict as `_actions["action:<id>"]`, so
	// the SPA has nothing to evaluate. They are config, not secrets; the
	// omission keeps the client from growing its own evaluator.
	AvailableOn *ActionScope `yaml:"available_on,omitempty" json:"-"`

	// When is a predicate expression (the condition language of list
	// `condition:`) that the entity must satisfy for a detail-page action.
	// It is evaluated against the entity as the caller may see it, after
	// field redaction, so a hidden property reads as unset. Requires
	// AvailableOn; `related(...)` is refused at load.
	When string `yaml:"when,omitempty" json:"-"`

	// Permission names a global ACL permission the caller must hold to run
	// this action, on every surface. Empty means no permission check, which
	// is the behavior before the key existed.
	//
	// An INTENT gate, like a document's `permission:`, not the write
	// boundary: it is answered by the request read gate, which holds every
	// permission when no acl.yaml is configured and under --read-only. The
	// script's writes stay bounded by the caller's own ACL in either case.
	Permission string `yaml:"permission,omitempty" json:"-"`

	// Capabilities declares which ambient capabilities this action's script
	// may reach — http, ai, mail, write_file, and named secrets (TKT-YH52OM,
	// TKT-JVHSOZ). Omitting it grants NONE of them.
	//
	// An action is invoked over HTTP by whoever may POST /_action/{id}, so it
	// is not an operator-shell surface: the grant has to be written down by
	// the operator who authored the action, in the same file as the script:
	// reference. `secrets` is a LIST of key names, never a bool — an action
	// that needs one webhook token must not also receive the database DSN.
	//
	// Not serialized to JSON: the SPA has no use for it, and an action's
	// capability grant is not part of its affordance.
	Capabilities metamodel.Capabilities `yaml:"capabilities,omitempty" json:"-"`

	// Request opts this action into request-scoped execution (TKT-EFMRQM):
	// the script sees the inbound body, query string and allowlisted headers
	// through `rela.request`. Omitting it is the default and reproduces the
	// pre-TKT-EFMRQM behavior exactly — the handler reads `entity_id` out of
	// the body and nothing else reaches the script.
	//
	// Opt-in per action rather than always-on because the request is
	// attacker-supplied and this endpoint is reachable by anyone who may POST
	// an action. An operator who has not asked for the body should not have
	// their script's error messages, cache keys or `rela.output` start
	// carrying it.
	//
	// Not serialized to JSON, for the same reason as Capabilities: it is the
	// action's execution contract, not an affordance the SPA renders.
	Request *ActionRequest `yaml:"request,omitempty" json:"-"`

	// AllowACLBypass, set to `write`, gives the script rela.bypass_acl with
	// one method, admin.update_entity, limited to ElevatedUpdates
	// (TKT-JA5SABG). Any other value is a load error; see
	// validateActionElevation for the rules.
	AllowACLBypass metamodel.ACLBypass `yaml:"allow_acl_bypass,omitempty" json:"-"`

	// ElevatedUpdates maps an entity type to the properties
	// admin.update_entity may write on it, past the caller's write access.
	// A faced type is keyed `type@face`, one key per face. Requires
	// AllowACLBypass.
	ElevatedUpdates map[string][]string `yaml:"elevated_updates,omitempty" json:"-"`

	// Style is how an entity page draws the action's button: empty for the
	// normal secondary button, [ActionStyleDanger] for a destructive one.
	// Other values are a load error. Lists, boards and the sidebar ignore it.
	Style ActionStyle `yaml:"style,omitempty" json:"style,omitempty"`

	// Order places the action among the other actions on an entity page:
	// lower first, then by label. Zero, the value when the key is absent, is
	// a position like any other, so an action without it sits between the
	// negative and the positive ones. Lists, boards and the sidebar keep
	// their own order.
	Order ActionOrder `yaml:"order,omitempty" json:"order,omitempty"`
}

// ActionOrder is an action's `order:`, decoded strictly: yaml.v3 would
// truncate `order: 1.5` to 1 without a word, as it would a span.
type ActionOrder int

// UnmarshalYAML decodes an order, rejecting a non-integer number.
func (o *ActionOrder) UnmarshalYAML(value *yaml.Node) error {
	n, err := decodeWholeNumber(value, "order must be a whole number")
	if err != nil {
		return err
	}
	*o = ActionOrder(n)
	return nil
}

// ActionStyle is the `style:` of an action.
type ActionStyle string

// ActionStyleDanger draws the action as a destructive button.
const ActionStyleDanger ActionStyle = "danger"

// ActionScope names where an action is offered on entity detail pages.
type ActionScope struct {
	// EntityTypes are the types whose detail page offers the action.
	// Required, and each must be declared in the metamodel.
	EntityTypes []string `yaml:"entity_types"`
	// Faces narrows the offer to these content states. Empty means every
	// face, including the bare state of a faceless type. Each face must be
	// declared on every listed type.
	Faces []string `yaml:"faces,omitempty"`
}

// ActionConditionID names the compiled `when:` of one action for one entity
// type. An action may list several types and compiles once per type, so the
// action id alone does not identify a program.
//
// The separator cannot occur in an action id (validateActions allows only
// [a-z0-9_-]), so [SplitActionConditionID] recovers both halves exactly.
func ActionConditionID(actionID, entityType string) string {
	return actionID + ":" + entityType
}

// SplitActionConditionID reverses [ActionConditionID].
func SplitActionConditionID(id string) (actionID, entityType string, ok bool) {
	return strings.Cut(id, ":")
}

// ActionConfirm is an action's `confirm:` value: a boolean, or the text to
// show in the confirmation dialog. A non-empty string implies confirmation;
// an empty string means none.
type ActionConfirm struct {
	Enabled bool
	Text    string
}

// UnmarshalYAML accepts `confirm: true|false` and `confirm: "text"`.
func (c *ActionConfirm) UnmarshalYAML(value *yaml.Node) error {
	var b bool
	if value.Tag == "!!bool" {
		if err := value.Decode(&b); err != nil {
			return err
		}
		*c = ActionConfirm{Enabled: b}
		return nil
	}
	if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
		return errors.New("confirm must be a boolean or a string")
	}
	// YAML 1.2 reads an unquoted yes/no/on/off as a string, so `confirm: yes`
	// would silently become the dialog text "yes". Refuse it; a quoted value
	// is taken as the text the operator meant.
	if yamlscalar.PlainYAML11Bool(value) {
		return fmt.Errorf("confirm: %q is not a boolean; use true or false, or quote it to show it as text",
			strings.TrimSpace(value.Value))
	}
	*c = ActionConfirm{Enabled: value.Value != "", Text: value.Value}
	return nil
}

// MarshalYAML writes the same shape UnmarshalYAML reads.
func (c ActionConfirm) MarshalYAML() (any, error) {
	if c.Text != "" {
		return c.Text, nil
	}
	return c.Enabled, nil
}

// MarshalJSON serves the text when there is one and a boolean otherwise, so a
// client that only knows the boolean form still reads a string as "confirm".
func (c ActionConfirm) MarshalJSON() ([]byte, error) {
	if c.Text != "" {
		return json.Marshal(c.Text)
	}
	return json.Marshal(c.Enabled)
}

// IsZero reports whether no confirmation is configured.
func (c ActionConfirm) IsZero() bool { return !c.Enabled && c.Text == "" }

// ActionRequest declares which parts of the inbound HTTP request an action's
// script may see (TKT-EFMRQM). Everything is opt-in and off by default.
type ActionRequest struct {
	// Body exposes the request body as `rela.request.body` (a table when the
	// payload is JSON or a form) and `rela.request.raw` (the bytes as a
	// string). Off by default.
	Body bool `yaml:"body,omitempty"`

	// Query exposes the URL query string as `rela.request.query`.
	Query bool `yaml:"query,omitempty"`

	// Headers is an ALLOWLIST of header names reachable as
	// `rela.request.headers`. Never pass-through: request headers carry
	// session cookies, bearer tokens and proxy-injected identity assertions,
	// and a script that could read any header could persist one into entity
	// content or echo it in its own response body. The same load-time floor as
	// a declarative webhook applies underneath (isForbiddenWebhookHeader), so
	// the always-wrong names are refused however the operator spells them.
	Headers []string `yaml:"headers,omitempty"`

	// MaxBodyBytes optionally overrides DefaultActionMaxBodyBytes. Zero means
	// the default; the same operator ceiling as a webhook applies.
	MaxBodyBytes int64 `yaml:"max_body_bytes,omitempty"`
}

// AppConfig holds display metadata for the application.
type AppConfig struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	// Language is the project's default interface language for the web app,
	// as a BCP 47 tag ("nl", "nl-BE"). It applies when the user has chosen
	// no language on the Settings page, and it wins over the browser's
	// language. Empty means "follow the browser".
	//
	// It covers the app's own text (menus, buttons, errors), not the
	// operator's labels, which are already written in one language.
	// Validated at load: the tag must parse, and its base language must be
	// one of [SupportedUILanguages]. A region (nl-BE) is kept for date and
	// number formatting.
	Language string `yaml:"language,omitempty"`
	// Languages are the interface languages a user may pick on the Settings
	// page, as base languages from [SupportedUILanguages] ("en", "nl"). Empty
	// means all of them. The app shows only these, whatever the browser
	// prefers, and with a single one the Settings page offers no choice.
	// The first is the fallback when nothing else matches. Validated at
	// load; app.language must be one of them.
	Languages []string `yaml:"languages,omitempty"`
	// TimeZone is the project's time zone, as an IANA name such as
	// "Europe/Amsterdam". Clients show dates and times in it. Empty means
	// each device uses its own. Validated at load.
	TimeZone string `yaml:"time_zone,omitempty"`
	// Logo is an image of the app for the pages shown before a workspace
	// loads, such as a suspended workspace, where the logo uploaded on the
	// Settings page cannot be read. A root-relative path or an https URL,
	// validated at load like the account links. Empty shows the app name.
	Logo string `yaml:"logo,omitempty" json:"logo,omitempty"`
	// DefaultWorld names the world a request lands in when the URL carries no
	// `?world=`. Empty (the default) means the default world — the raw stored
	// faces, which is right for an authoring tool and wrong for a reader.
	//
	// An ISMS wants `published` here: browsing shows what is in force, and a
	// draft is reached deliberately by naming an editorial world. Without it
	// the two are inverted — the draft is what you land on, and the published
	// policy is the thing you need to know a URL parameter to see.
	//
	// # Why per-deployment and not per-list
	//
	// A world is ONE consistent view of the whole graph, and per-type
	// variation already lives inside it (`overrides:` on the world, keyed by
	// entity type). So a mixed project — policies plus a multilingual blog —
	// needs one setting, not a matrix: `published` with
	// `overrides: {blog-post: [en]}` serves each type through its own chain.
	//
	// # Presentation, not policy
	//
	// This is a browsing default, so it lives with the app config rather than
	// in schema.yaml beside the world definitions. It changes which face a
	// bare URL resolves to; it grants nothing. The world's read grant is
	// re-checked per request exactly as it is for an explicit `?world=`, so
	// pointing this at a world the caller may not read yields that world's
	// ordinary denial, not an escalation.
	//
	// # Applied by the SERVER, for every client
	//
	// Enforced in httpapi's attachWorld/resolveWorld, so `curl` and the SPA
	// land in the same world for the same URL. This was SPA-only at first —
	// serialized to `/_schema` and applied in useWorld.ts — and that was a
	// defect: a face-scoped role read NOTHING from the raw API despite a
	// valid grant, which reads as a broken ACL rather than a missing
	// parameter.
	//
	// Two limits keep it from breaking things it should not touch. It applies
	// only to READ methods (a write addresses a face by id and never rides a
	// world), and only to routes that can serve a non-default world — most
	// cannot, so a blanket default would turn every bare request to
	// relations/attachments/exports into a 422. An explicit `?world=default`
	// remains the way to ask for the raw stored faces.
	//
	// The CLI and MCP do NOT honor it yet: their reads still reach the store
	// through unscoped call sites, so applying a world there would serve
	// default-world data under a published-world request. See the `--world`
	// note in internal/cli/kong.go.
	//
	// Validated at load: naming an undeclared world is a startup error, since
	// a typo would otherwise silently serve the default world to everyone and
	// look like the feature was never configured.
	DefaultWorld string `yaml:"default_world,omitempty" json:"default_world,omitempty"`
	// WorldSwitcher places the web app's world switcher: `header` (the
	// default, also when empty) shows it in the sidebar header whenever two
	// or more worlds are listed, `none` never shows it.
	//
	// `none` is for a project whose worlds are wiring rather than views a
	// reader picks: the faces of a record, or a feed world for a publisher.
	// Readers then move between a record's faces with the face toggle on
	// its detail page, and a world stays reachable through `?world=`.
	//
	// Presentation, not policy, which is why it lives here and not in
	// schema.yaml: it changes no world, grant or default. Validated at load.
	WorldSwitcher string `yaml:"world_switcher,omitempty" json:"world_switcher,omitempty"`
	// MaxAttachmentBytes optionally overrides the product-wide default
	// per-attachment upload cap (see httpapi.DefaultMaxAttachmentBytes).
	// Zero or unset means use the default. Set this lower for
	// semi-untrusted deployments. The store backends also enforce their
	// own backstop guard independent of this value.
	MaxAttachmentBytes int64 `yaml:"max_attachment_bytes,omitempty" json:"max_attachment_bytes,omitempty"`
	// PlantUMLServerURL is the base URL of a PlantUML rendering server (e.g.
	// "https://plantuml.internal.example.com"). When set, the SPA renders
	// ```plantuml fenced code blocks as diagrams by pointing an <img> at
	// "<url>/svg/<encoded>". Empty (the default) disables PlantUML rendering
	// entirely — blocks degrade to plain code, and no diagram source ever
	// leaves the browser. Deliberately not defaulted to the public
	// plantuml.com server: that would silently publish private diagram source
	// to a third party. Operators opt in by configuring a server they trust.
	// For the same reason http:// is accepted only for loopback hosts (the
	// local-sidecar case, where there is no network segment to observe); any
	// other host must use https, since the source travels inside the URL.
	PlantUMLServerURL string `yaml:"plantuml_server_url,omitempty" json:"plantuml_server_url,omitempty"`
	// DisableCustomInjection turns off referencing the operator's
	// custom/custom.css and custom/custom.js from the SPA shell, guaranteeing a
	// stock UI.
	//
	// Named as a *disable* flag against the opt-in direction of its
	// neighbors because the feature is on by default: dropping custom.css into
	// custom/ should just work, with no second step. An operator who
	// wants to guarantee an unmodified UI (or to bisect whether a
	// customisation is causing a bug) sets this to true. Files in custom/ remain
	// individually fetchable under /_custom/ either way — only the shell
	// references are suppressed.
	DisableCustomInjection bool `yaml:"disable_custom_injection,omitempty" json:"disable_custom_injection,omitempty"`
}

// Form defines a create/edit form for an entity type.
//
// A form is EITHER single-page (Fields/Relations at the top level) OR a wizard
// (Steps). The two are mutually exclusive — validateForms rejects a form that
// sets both. A wizard renders one step at a time with next/back navigation;
// single-page remains the default and is unchanged when Steps is empty.
type Form struct {
	EntityType  string           `yaml:"entity_type" json:"entity"`
	Title       string           `yaml:"title" json:"title"`
	Description string           `yaml:"description" json:"description,omitempty"`
	Mode        string           `yaml:"mode" json:"mode,omitempty"`
	Body        *bool            `yaml:"body,omitempty" json:"body,omitempty"`
	Fields      []FormField      `yaml:"fields" json:"fields"`
	Relations   []FormRelation   `yaml:"relations" json:"relations,omitempty"`
	Steps       []FormStep       `yaml:"steps,omitempty" json:"steps,omitempty"`
	SidePanel   *SidePanelConfig `yaml:"side_panel,omitempty" json:"side_panel,omitempty"`
}

// FormStep is one ordered, titled step of a wizard form. VisibleWhen is an
// optional condition expression (see the frontend conditions engine) evaluated
// against earlier field values; when it evaluates false the step is skipped in
// navigation and its values are excluded from the submitted entity.
type FormStep struct {
	Title       string `yaml:"title" json:"title"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Details is longer markdown help for the step, shown collapsed below
	// Description behind a "More information" toggle.
	Details     string         `yaml:"details,omitempty" json:"details,omitempty"`
	VisibleWhen string         `yaml:"visible_when,omitempty" json:"visible_when,omitempty"`
	Fields      []FormField    `yaml:"fields,omitempty" json:"fields,omitempty"`
	Relations   []FormRelation `yaml:"relations,omitempty" json:"relations,omitempty"`
}

// SidePanelConfig defines an optional context panel shown alongside a form.
// It reuses the view traversal and section display system.
type SidePanelConfig struct {
	Traverse []ViewTraverse `yaml:"traverse" json:"traverse"`
	Sections []ViewSection  `yaml:"sections" json:"sections"`
}

// ClearWhenHidden values. Default (empty) is ClearWhenHiddenNo: a
// condition-hidden field KEEPS its stored value (BUG-FB0LN8).
//
//	no       keep the value; hide → reveal is lossless (default)
//	yes      clear it when the branch hides
//	confirm  ask first; on decline, undo the triggering change too
//
// "confirm" is not merely "yes with a prompt" — it can also UNDO the change
// that triggered it, which "yes" never does.
//
// It was rejected outright until TKT-7S5735: it needs the form to separate
// "the user proposed a change" from "the change was committed", and an edit
// used to mutate form state and arm the autosave in one step, so a decline had
// to reconstruct state after the fact. That is where several bugs lived. The
// propose/commit seam now decides before anything is applied, so a decline is
// a true no-op rather than a rollback.
const (
	ClearWhenHiddenNo      = "no"
	ClearWhenHiddenYes     = "yes"
	ClearWhenHiddenConfirm = "confirm"
)

// ValidClearWhenHidden is the allowlist for FormField.ClearWhenHidden.
var ValidClearWhenHidden = map[string]bool{
	ClearWhenHiddenNo:      true,
	ClearWhenHiddenYes:     true,
	ClearWhenHiddenConfirm: true,
}

// FormField defines a single field in a form.
//
// VisibleWhen / RequiredWhen are optional condition expressions (see the
// frontend conditions engine) evaluated against earlier field values. They are
// opaque strings to Go — the SPA parses and evaluates them; the `rela` config
// lint checks them syntactically. VisibleWhen hides the field when false;
// RequiredWhen makes the field required only when true. See ClearWhenHidden
// for what happens to a hidden field's stored value.
type FormField struct {
	Property    string `yaml:"property" json:"property"`
	Label       string `yaml:"label" json:"label,omitempty"`
	Placeholder string `yaml:"placeholder" json:"placeholder,omitempty"`
	Help        string `yaml:"help" json:"help,omitempty"`
	// Hint is markdown help behind an info button next to the label, for
	// guidance too long to show below the field at all times.
	Hint         string `yaml:"hint,omitempty" json:"hint,omitempty"`
	Widget       string `yaml:"widget" json:"widget,omitempty"`
	Required     *bool  `yaml:"required,omitempty" json:"required,omitempty"`
	RequiredWhen string `yaml:"required_when,omitempty" json:"required_when,omitempty"`
	VisibleWhen  string `yaml:"visible_when,omitempty" json:"visible_when,omitempty"`
	// ClearWhenHidden decides the fate of this field's STORED value when
	// VisibleWhen turns false (BUG-FB0LN8). "" / "no" (default) keeps it —
	// hiding is presentation, not a delete; "yes" clears it. Per-FIELD only:
	// a step hiding is simply "all of its fields hid", each honoring its own
	// setting, so there is no step-level key.
	ClearWhenHidden string              `yaml:"clear_when_hidden,omitempty" json:"clear_when_hidden,omitempty"`
	Default         string              `yaml:"default" json:"default,omitempty"`
	Hidden          bool                `yaml:"hidden" json:"hidden,omitempty"`
	Transitions     map[string][]string `yaml:"transitions,omitempty" json:"transitions,omitempty"`

	// KeepOnAddAnother carries this field's value across a "Create & add
	// another" reset (TKT-7YHKD1) instead of clearing it. The reset is clean by
	// default; a field opts OUT of being cleared, so forgetting the key loses
	// one re-entry rather than silently writing a stale value into every
	// subsequent record.
	//
	// Named for the button, not "sticky": it fires ONLY on that action, never
	// on an ordinary page load, and a general-sounding name would invite the
	// wrong expectation.
	//
	// Unlike FormRelation.Span this MUST serialize — the SPA is what performs
	// the reset, so a `json:"-"` here would leave the key visible to the
	// validator and invisible to the code that needs it.
	KeepOnAddAnother bool `yaml:"keep_on_add_another,omitempty" json:"keep_on_add_another,omitempty"`

	// Span places the field on the 12-column layout grid; 0 means full width.
	// Same semantics as ViewSectionField.Span — forms and view sections are
	// separate structs but share one layout model, so an author doesn't have
	// to learn two.
	Span Span `yaml:"span,omitempty" json:"span,omitempty"`
}

// SpanColumns is the width of the layout grid that FormField.Span and
// ViewSectionField.Span address. 12 is the Filament/Bootstrap convention,
// chosen because it divides cleanly into halves, thirds, quarters and sixths.
//
// Mirrored by SPAN_COLUMNS in frontend/src/utils/fieldSpan.ts and by the
// `repeat(12, ...)` literal in frontend/src/styles/properties-list.css. The CSS
// copy is unavoidable (media queries and repeat() need literals); keep all
// three in step if the grid width ever changes.
const SpanColumns = 12

// Span is a field's width on the layout grid, decoded strictly.
//
// It exists as a named type ONLY to reject a fractional value. yaml.v3 happily
// decodes `span: 6.5` into a plain int as 6 — it rejects `span: half` and
// `span: true` but truncates a float in silence. An author reaching for "half
// of a third" would get 6 and no diagnostic, which is precisely the
// layout-ignores-what-you-wrote failure the loud validation exists to prevent.
// validateSpan cannot catch it: by the time it sees an int, the fraction is
// already gone.
type Span int

// UnmarshalYAML decodes a span, rejecting non-integer numbers.
func (s *Span) UnmarshalYAML(value *yaml.Node) error {
	n, err := decodeWholeNumber(value, "span must be a whole number of columns")
	if err != nil {
		return err
	}
	*s = Span(n)
	return nil
}

// decodeWholeNumber decodes a YAML number that must be whole. yaml.v3 would
// truncate 6.5 to 6 when decoding into an int, so the value is read as a
// float first. what starts the error message; the line is appended.
func decodeWholeNumber(value *yaml.Node, what string) (int, error) {
	var f float64
	if err := value.Decode(&f); err != nil {
		// Not a number at all: let the int decode produce the usual
		// "cannot unmarshal !!str into int" message rather than inventing one.
		var i int
		if err := value.Decode(&i); err != nil {
			return 0, err
		}
		return i, nil
	}
	if f != math.Trunc(f) || math.Abs(f) > maxWholeNumber {
		return 0, fmt.Errorf("%s, got %v (line %d)", what, f, value.Line)
	}
	return int(f), nil
}

// maxWholeNumber bounds decodeWholeNumber so a float64 holds the value
// exactly and the int conversion cannot overflow.
const maxWholeNumber = 1 << 31

// validateCalendarColor reports a config error for an unknown color name.
// An empty value means "use the default" and is always valid.
func validateCalendarColor(color, context string) []string {
	if color == "" {
		return nil
	}
	if _, err := ParseNamedColor(color); err != nil {
		return []string{fmt.Sprintf("%s: %v", context, err)}
	}
	return nil
}

// NoIcon is the reserved name meaning "render no icon at all".
//
// Re-exported from icondefs so callers in this package need not import it, and
// so the sentinel has exactly one definition. See icondefs.NoIcon for why it
// travels as a literal rather than being flattened to "".
const NoIcon = icondefs.NoIcon

// DerivedIconNames re-exports the glyphs the server picks for a navigation
// entry from its kind, so the handler names them instead of repeating string
// literals the SPA must independently agree with.
var DerivedIconNames = icondefs.DerivedNames

// validateIconName reports a config error for an unknown icon name.
//
// Loud at load, like validateSpan: the SPA falls back to a default icon so a
// stale config still renders, but silently swapping an author's chosen icon for
// a generic one with no diagnostic is the failure mode strict validation exists
// to prevent.
//
// Two names are valid without being in the registry. An empty name means "use
// the icon derived from this entry's kind" — the default. NoIcon means "draw
// nothing", which is a different instruction and deliberately not spelled as
// the empty string.
//
// The message suggests rather than enumerates. It used to join every valid
// name, which was reasonable at sixteen and is a multi-kilobyte wall at two
// hundred; the full list now lives in the documentation, which the enumeration
// existed to substitute for.
func validateIconName(icon, context string) []string {
	if icon == "" || icon == NoIcon || ValidIconNames[icon] {
		return nil
	}
	msg := fmt.Sprintf("%s: unknown icon %q", context, icon)
	if s := suggestIcon(icon); s != "" {
		msg += fmt.Sprintf(" (did you mean %q?)", s)
	}
	return []string{msg + fmt.Sprintf(
		"; use %q for no icon, or see docs/data-entry.md#icon-names for all %d names",
		NoIcon, len(ValidIconNames))}
}

// suggestIcon returns the closest valid icon name, or "" if nothing is close.
//
// Scans in sorted order so a tie resolves to the same name every run: an error
// message that changed between identical runs would be maddening to test and to
// read. The distance cap keeps a wild typo from suggesting an unrelated name,
// which is less useful than offering nothing.
func suggestIcon(name string) string {
	const maxDistance = 3

	// NoIcon is a candidate even though it is not in the registry: suggestion
	// cares about what is legal to WRITE, not what draws a glyph. Without it,
	// `None` — a spelling authors reach for by reflex — scored closest to
	// "done" and the message confidently recommended a green check mark.
	candidates := append(slices.Sorted(maps.Keys(ValidIconNames)), NoIcon)
	slices.Sort(candidates)

	best, bestDist := "", maxDistance+1
	for _, candidate := range candidates {
		d := editDistance(strings.ToLower(name), candidate)
		if d < bestDist {
			best, bestDist = candidate, d
		}
	}
	if bestDist > maxDistance {
		return ""
	}
	return best
}

// editDistance is the Levenshtein distance between two strings, in BYTES.
//
// Bytes, not runes, is safe here because the generator rejects a non-ASCII icon
// name (isASCIIKebab), so every candidate is single-byte. A multi-byte value
// can still arrive as the misspelling being matched, and it simply scores
// further away and falls off the distance cap — no suggestion rather than a
// wrong one, which is the right direction to fail.
//
// Two rolling rows rather than a full matrix: icon names are short, but this
// runs once per candidate per bad name, so the allocation is worth avoiding.
func editDistance(a, b string) int {
	if a == b {
		return 0
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, min(curr[j-1]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

// validateSpan reports a config error for an out-of-range span.
//
// Deliberately loud rather than clamped: this codebase validates app.yaml
// strictly at load (ValidateConfig even suggests corrections for typo'd keys),
// so silently rendering `span: 13` as full width would leave an author with a
// layout that ignores what they wrote and no diagnostic to grep for. The
// frontend still defends independently — a bad value arriving over the wire
// falls back to full width rather than emitting broken CSS.
func validateSpan(span Span, context string) []string {
	if span == 0 || (span >= 1 && span <= SpanColumns) {
		return nil
	}
	return []string{fmt.Sprintf("%s: span %d is out of range (must be 1-%d, or omitted for full width)",
		context, span, SpanColumns)}
}

// FormRelation defines a relation field in a form. VisibleWhen is an optional
// condition expression (see FormField) that hides the relation widget when
// false.
type FormRelation struct {
	Relation   string    `yaml:"relation" json:"relation"`
	Direction  Direction `yaml:"direction" json:"direction,omitempty"`
	TargetType string    `yaml:"target_type" json:"target_type,omitempty"`
	Label      string    `yaml:"label" json:"label,omitempty"`
	// Help and Hint are markdown help, as on FormField: Help below the
	// widget, Hint behind an info button next to the label. Without Help the
	// SPA shows the relation type's description.
	Help         string             `yaml:"help" json:"help,omitempty"`
	Hint         string             `yaml:"hint,omitempty" json:"hint,omitempty"`
	Required     bool               `yaml:"required" json:"required,omitempty"`
	Default      RelationDefault    `yaml:"default,omitempty" json:"has_default,omitempty"`
	VisibleWhen  string             `yaml:"visible_when,omitempty" json:"visible_when,omitempty"`
	Widget       string             `yaml:"widget" json:"widget,omitempty"`
	Display      string             `yaml:"display" json:"display,omitempty"`
	Properties   []RelationProperty `yaml:"properties" json:"properties,omitempty"`
	Fields       []ViewSectionField `yaml:"fields" json:"fields,omitempty"`
	EmptyMessage string             `yaml:"empty_message" json:"empty_message,omitempty"`

	// KeepOnAddAnother carries this relation's selection across a
	// "Create & add another" reset (TKT-7YHKD1). See the FormField field of the
	// same name; relations are included because the batch context most worth
	// keeping (a project, an assignee) is usually a relation, not a property.
	KeepOnAddAnother bool `yaml:"keep_on_add_another,omitempty" json:"keep_on_add_another,omitempty"`

	// Span is captured ONLY so it can be rejected. A relation renders via the
	// card/picker widgets, which have a natural minimum width — a narrow grid
	// column would break them — so unlike a form field, a relation has no
	// meaningful span. Without this field yaml.v3 would drop the key in
	// silence, and an author who wrote `span: 6` here (reasonably, since it
	// works one line above on a field) would get no error and no effect.
	// validateFormRelation turns it into a specific message instead.
	Span Span `yaml:"span,omitempty" json:"-"`
}

// RelationProperty defines an editable property on a relation.
type RelationProperty struct {
	Property string `yaml:"property" json:"property"`
	Label    string `yaml:"label" json:"label,omitempty"`
	Required bool   `yaml:"required" json:"required,omitempty"`
}

// List defines a list view for an entity type.
//
// Header and Footer carry admin-authored markdown rendered above and below the
// list, respectively (sanitized client-side via renderMarkdown). Description
// predates this feature but was never rendered; the SPA now adopts it as a
// fallback for Header (used only when Header is empty) so existing configs that
// happen to set it get a header region without a rewrite.
type List struct {
	EntityType string `yaml:"entity_type" json:"entity"`
	// ListTypes holds the extra row types and where the create button
	// leads. See [ListTypes].
	ListTypes      `yaml:",inline"`
	Title          string `yaml:"title" json:"title"`
	ListText       `yaml:",inline"`
	Columns        []ListColumn    `yaml:"columns" json:"columns"`
	Sort           []SortSpec      `yaml:"sort,omitempty" json:"default_sort,omitempty"`
	Filters        []FilterConfig  `yaml:"filters" json:"filters,omitempty"`
	FilterControls []FilterControl `yaml:"filter_controls" json:"filter_controls,omitempty"`
	// Condition is a predicate expression ANDed with Filters, for a
	// membership rule Filters cannot express: `or`, grouping, negation of a
	// compound, and the date arithmetic host functions.
	//
	// A SEPARATE key from Filters rather than a richer operator, for the
	// reason next actions and automations keep `query:`/`condition:` apart
	// (docs/data-entry.md): the two syntaxes overlap without erroring, so
	// filter.Parse reads `days_between(entity.due, today()) <= 7` as a
	// filter on a property NAMED that, matches nothing, and goes quiet. The
	// key is the declaration of intent; do not add dialect sniffing.
	//
	// Compiled at config load (conditionlint.CompileViewConditions) against
	// EntityType. `rela validate` refuses a condition that does not compile.
	// The server logs it and still starts, and that view answers HTTP 500
	// rather than showing unfiltered rows.
	//
	// Note the dialect difference an author will hit: this is Lua
	// expression syntax, so inequality is `~=` and an unset property is
	// NOT equal to any value — where a Filters `!=` excludes unset rows.
	Condition string `yaml:"condition,omitempty" json:"condition,omitempty"`

	// QueryScope names a `query_scopes:` entry on this view's entity type,
	// deciding which rows are members. Absent means the type's `default`
	// scope applies (if it declares one); `all` withdraws that default.
	//
	// A name the type does not declare is a config error, never a silent
	// fallback to unfiltered — that is the difference between a typo showing
	// nothing and a typo showing archived records to everyone.
	QueryScope string `yaml:"query_scope,omitempty" json:"query_scope,omitempty"`

	ListForms   `yaml:",inline"`
	PageSize    int `yaml:"page_size" json:"page_size,omitempty"`
	ListActions `yaml:",inline"`

	// ExportRender is an optional Lua script (relative path under scripts/,
	// e.g. "docs/ticket_report.lua") that renders THIS LIST for export. When
	// set, "Export as PDF/ODT" on the list routes through the script instead
	// of the built-in column table, so an operator fully controls the
	// exported document (grouped sections, summaries, a cover header —
	// anything a table cannot express).
	//
	// The script runs in list-document mode and receives the rows the server
	// already resolved: rela.document.rows()/row(i)/count, plus the resolved
	// query as read-only context. It must NOT derive its own row set — the
	// handler resolved exactly the ACL-scoped, filtered, sorted, capped set
	// the user is looking at, and re-querying would both diverge from that
	// view and escape the row cap. Empty → built-in column table.
	ExportRender string `yaml:"export_render,omitempty" json:"export_render,omitempty"`

	ListArrangement `yaml:",inline"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
	// Assign is what an item gets when it enters this list: the create
	// form's prefill, a drop on the list's sidebar entry, and an action's
	// `assign:`. Nil: the list assigns nothing. See [Assign].
	Assign *Assign `yaml:"assign,omitempty" json:"assign,omitempty"`
}

// ListText holds the text shown around the rows, and in place of them when
// there are none. It is embedded inline in [List], so its keys sit directly on
// the list in YAML and JSON.
type ListText struct {
	Header      string `yaml:"header" json:"header,omitempty"`
	Footer      string `yaml:"footer" json:"footer,omitempty"`
	Description string `yaml:"description" json:"description,omitempty"`
	// EmptyMessage replaces the text an empty list shows ("No People
	// found."). Empty: the SPA builds that text from the type's plural label.
	EmptyMessage string `yaml:"empty_message,omitempty" json:"empty_message,omitempty"`
}

// ListForms names the forms that create and edit a row, and the view a row
// opens. It is embedded inline in [List], so its keys sit directly on the list in
// YAML and JSON.
type ListForms struct {
	CreateForm string `yaml:"create_form" json:"create_form,omitempty"`
	EditForm   string `yaml:"edit_form" json:"edit_form,omitempty"`
	DetailView string `yaml:"detail_view" json:"detail_view,omitempty"`
}

// ListActions holds the action ids a list offers, on its rows and in its page
// header. It is embedded inline in [List], so its keys sit directly on the list
// in YAML and JSON.
type ListActions struct {
	Actions []string `yaml:"actions,omitempty" json:"actions,omitempty"`

	// ToolbarActions are ids of actions offered as buttons in the list's page
	// header, beside the create button. They run WITHOUT a selected row,
	// through the same entity-less POST /_action/{id} path as a navigation
	// entry's `action:`, so each must name a script action that is not
	// entity-bound (no `available_on:`) and has a label (validateActions).
	//
	// A list key rather than an `available_on: {lists: ...}` scope on the
	// action: available_on makes an action entity-bound, and every surface
	// that references an action by id (list `actions:`, navigation `action:`,
	// `piles.actions`) names it from the surface side.
	//
	// Placement, not authorization: the list response offers a button as
	// `_actions["action:<id>"]` only to principals holding the action's
	// `permission:`, and the action endpoint re-checks it on every run.
	ToolbarActions []string `yaml:"toolbar_actions,omitempty" json:"toolbar_actions,omitempty"`
}

// ListArrangement holds how the rows are laid out beyond the list's sort: in
// sections, or in an order each user drags. It is embedded inline in [List], so
// its keys sit directly on the list in YAML and JSON.
type ListArrangement struct {
	// GroupBy splits the list into sections by one property. Nil means the
	// list is flat and paged. See [ListGroupBy].
	GroupBy *ListGroupBy `yaml:"group_by,omitempty" json:"group_by,omitempty"`
	// Order is the list's `order:`. [ListOrderManual] lets each user drag
	// the rows into their own order (TKT-AVNEX5T). Empty: the list sort.
	Order string `yaml:"order,omitempty" json:"order,omitempty"`
}

// ListColumn defines a column in a list view. A column is one of four
// kinds, and sets exactly one of their keys: a Property (entity property),
// a Relation (relation type whose target titles are shown comma-separated),
// Face (the face each row was served in) or Busy (a channel type's busy
// indicator). For relation columns, Direction controls whether to show
// outgoing (default) or incoming edges. Use "incoming" to display entities
// that point to the current row.
type ListColumn struct {
	Property  string    `yaml:"property" json:"property,omitempty"`
	Relation  string    `yaml:"relation" json:"relation,omitempty"`
	Direction Direction `yaml:"direction" json:"direction,omitempty"` // "outgoing" (default) or "incoming"
	Label     string    `yaml:"label" json:"label,omitempty"`
	Sortable  bool      `yaml:"sortable" json:"sortable,omitempty"`
	Link      string    `yaml:"link" json:"link,omitempty"`
	// Face shows the face each row was served in, by its label (such as
	// "Vastgesteld" or "Concept"), for a type that declares faces. It takes
	// neither Property nor Relation.
	Face bool `yaml:"face" json:"face,omitempty"`
	// Busy names a channel type (TKT-TU3XH4). The column shows a busy
	// indicator while a channel of that type on the row is in a working
	// state, as [KanbanCardField.Busy] does on a card. It takes no other key
	// than Label, is never the first column, and a list has at most one.
	// Lists only: dashboard card and view section columns refuse it.
	Busy string `yaml:"busy" json:"busy,omitempty"`
	// Render makes a property column of a `display: table` view section
	// editable in place (TKT-4Q2EIVZ) when set to [RenderInput]. Like a
	// section field's render, it can only downgrade: a cell is an input when
	// the column opts in AND the reader may write the field. Only view
	// section `columns:` and `columns_by_type:` take it; the section-level
	// `render:` stays inert on a table, so no existing config becomes
	// editable on upgrade.
	Render string `yaml:"render,omitempty" json:"render,omitempty"`
	// Primary says whether the column stays in a list row that is too narrow
	// for every column, as on a phone or beside an open detail panel. Unset
	// keeps the default: enum badges, the face and the busy indicator stay,
	// other columns go. The title column always stays. Lists only: dashboard
	// card and view section columns refuse it.
	Primary *bool `yaml:"primary,omitempty" json:"primary,omitempty"`
	// Widget renders a list property column as a control the user flips in
	// place (TKT-M0AT73B): [ColumnWidgetToggle] for a checkbox,
	// [ColumnWidgetSwitch] for a switch. On and Off name the enum values the
	// two states write; a boolean property takes neither. Other says what a
	// row holding a third value shows. Lists only; see checkListToggleColumn.
	Widget string `yaml:"widget,omitempty" json:"widget,omitempty"`
	On     string `yaml:"on,omitempty" json:"on,omitempty"`
	Off    string `yaml:"off,omitempty" json:"off,omitempty"`
	Other  string `yaml:"other,omitempty" json:"other,omitempty"`
}

// SortSpec defines a single sort criterion for a list or dashboard card.
// This is the data-entry-specific alias matching the YAML config format.
// The migration system converts the legacy single-object format to a list.
type SortSpec = metamodel.SortSpec

// FilterConfig defines a static filter applied to a list.
type FilterConfig struct {
	Property string `yaml:"property" json:"property"`
	Operator string `yaml:"operator" json:"operator"`
	Value    string `yaml:"value" json:"value"`
}

// HasProperty reports whether the filter names a property to filter on
// (filters may also be written without one, e.g. operator-only entries
// that validation flags separately).
func (f FilterConfig) HasProperty() bool { return f.Property != "" }

// FilterControl defines a user-facing filter control in a list.
// Exactly one of Property or Relation must be set:
//   - Property: filter on a scalar property of the entity.
//   - Relation: filter by the target title of a relation; the relation name
//     must exist in the metamodel. Direction controls whether the filter
//     follows edges pointing FROM the row (outgoing, the default) or TO the
//     row (incoming). An incoming relation filter keeps rows whose incoming
//     source titles match the requested value, mirroring ListColumn.Direction.
//
// Label is an optional display label override for the control.
type FilterControl struct {
	Property  string    `yaml:"property,omitempty" json:"property,omitempty"`
	Relation  string    `yaml:"relation,omitempty" json:"relation,omitempty"`
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"` // "outgoing" (default) or "incoming"
	Label     string    `yaml:"label,omitempty" json:"label,omitempty"`
}

// Key returns the filter key (Relation if set, otherwise Property).
func (fc FilterControl) Key() string {
	if fc.Relation != "" {
		return fc.Relation
	}
	return fc.Property
}

// IsRelation returns true if this filter control filters by relation.
func (fc FilterControl) IsRelation() bool {
	return fc.Relation != ""
}

// QueryParamKey returns the URL query parameter key for this filter control.
func (fc FilterControl) QueryParamKey() string {
	return "filter_" + fc.Key()
}

// CurrentValue returns the current filter value from the given query parameters.
func (fc FilterControl) CurrentValue(query url.Values) string {
	return query.Get(fc.QueryParamKey())
}

// filterControlSource is one screen whose filter controls feed the shared
// list pipeline: a list, or a kanban (a board fetches its cards through the
// same list endpoint and sends its filters as `filter[...]` params). Kind is
// "list" or "kanban", for messages.
type filterControlSource struct {
	Kind       string
	ID         string
	EntityType string
	Controls   []FilterControl
}

// filterControlSources returns every list, then every kanban, each in sorted
// ID order, so every resolver and warning over filter controls sees the same
// deterministic order: a list wins over a kanban, and a lower ID over a
// higher one (RR-9MJRJG). Before kanbans were included, a relation control
// that only a board configured was not recognized by the list endpoint, so
// the board's relation filter matched nothing (BUG-GEMNW6).
func (c *Config) filterControlSources() []filterControlSource {
	sources := make([]filterControlSource, 0, len(c.Lists)+len(c.Kanbans))
	for _, id := range sortedListIDs(c) {
		list := c.Lists[id]
		for _, t := range list.RowTypes() {
			sources = append(sources, filterControlSource{
				Kind: "list", ID: id, EntityType: t, Controls: list.FilterControls,
			})
		}
	}
	kanbanIDs := make([]string, 0, len(c.Kanbans))
	for id := range c.Kanbans {
		kanbanIDs = append(kanbanIDs, id)
	}
	slices.Sort(kanbanIDs)
	for _, id := range kanbanIDs {
		kanban := c.Kanbans[id]
		sources = append(sources, filterControlSource{
			Kind: "kanban", ID: id, EntityType: kanban.EntityType, Controls: kanban.FilterControls,
		})
	}
	return sources
}

// RelationFilterDirection returns the configured Direction for a relation
// filter control keyed by relation on any list or kanban of the given entity
// type. Returns (DirectionOutgoing, false) when no such filter control is
// configured — callers use the `ok` return to decide whether a relation
// filter applies at all (RR-B0JPPL: a relation filter only applies when a
// control configures it).
//
// The first source in filterControlSources order wins, so the answer is
// deterministic when two screens of the same entity type configure the same
// relation with conflicting directions (RR-9MJRJG). CollectConfigWarnings
// surfaces such conflicts at load time; this resolver just needs a stable
// answer.
func (c *Config) RelationFilterDirection(entityType, relation string) (Direction, bool) {
	for _, src := range c.filterControlSources() {
		if src.EntityType != entityType {
			continue
		}
		for _, fc := range src.Controls {
			if fc.Relation == relation {
				// Normalize the empty (unset) YAML value to the outgoing
				// default so callers get a concrete direction.
				if fc.Direction.IsIncoming() {
					return DirectionIncoming, true
				}
				return DirectionOutgoing, true
			}
		}
	}
	return DirectionOutgoing, false
}

// HasPropertyFilterControl reports whether any list or kanban of the given
// entity type declares a property (non-relation) filter control for the named
// property. Used by the list pipeline to resolve a property/relation name
// collision in favor of the property when the config explicitly configures it
// as a property filter (RR-0HWAS0).
func (c *Config) HasPropertyFilterControl(entityType, property string) bool {
	for _, src := range c.filterControlSources() {
		if src.EntityType != entityType {
			continue
		}
		for _, fc := range src.Controls {
			if !fc.IsRelation() && fc.Property == property {
				return true
			}
		}
	}
	return false
}

// Kanban defines a kanban board view for an entity type.
//
// Header and Footer carry admin-authored markdown rendered above and below the
// board, respectively (sanitized client-side via renderMarkdown), matching the
// list info regions. Unlike List there is no Description fallback: that alias
// exists only because List.Description predated the feature and was already
// present in configs, and a Kanban has no such legacy field to accommodate.
type Kanban struct {
	EntityType     string `yaml:"entity_type" json:"entity"`
	Title          string `yaml:"title" json:"title"`
	KanbanText     `yaml:",inline"`
	ColumnProperty string `yaml:"column_property" json:"column_property"`
	// ColumnsFrom takes the columns from a single-valued relation instead of
	// an enum property (TKT-KJ3Q07). Exclusive with ColumnProperty.
	ColumnsFrom *KanbanColumnsFrom `yaml:"columns_from,omitempty" json:"columns_from,omitempty"`
	Columns     []KanbanColumn     `yaml:"columns,omitempty" json:"columns,omitempty"`
	KanbanLanes `yaml:",inline"`
	Card        KanbanCard `yaml:"card" json:"card"`
	// Layout is "" (columns side by side) or [LayoutWall]. A wall shows the
	// cards as a wrapping grid. Without columns it is one grid of all cards;
	// with ColumnsFrom the cards without a target form a pile on top, the
	// targets are groups below it, and dropping a card on a loose card
	// creates a new target (TKT-0VBQW0H).
	Layout string `yaml:"layout,omitempty" json:"layout,omitempty"`
	// ColumnSummary adds one line per entry under each column heading, such
	// as a count of the cards or the sum of an amount (TKT-SVLQQ6). Computed
	// by the SPA over the cards the reader can see.
	ColumnSummary  []Summary `yaml:"column_summary,omitempty" json:"column_summary,omitempty"`
	KanbanEditing  `yaml:",inline"`
	Filters        []FilterConfig  `yaml:"filters,omitempty" json:"filters,omitempty"`
	FilterControls []FilterControl `yaml:"filter_controls,omitempty" json:"filter_controls,omitempty"`
	// Condition is [List.Condition] for a board. The SPA names the board
	// with `kanban_id` on its collection read, and the server applies the
	// condition on the same path a list's goes through (lowered into the
	// store query where it can be, else on the redacted rows).
	Condition string `yaml:"condition,omitempty" json:"condition,omitempty"`

	// QueryScope names a `query_scopes:` entry on this view's entity type,
	// deciding which rows are members. Absent means the type's `default`
	// scope applies (if it declares one); `all` withdraws that default.
	//
	// A name the type does not declare is a config error, never a silent
	// fallback to unfiltered — that is the difference between a typo showing
	// nothing and a typo showing archived records to everyone.
	QueryScope string `yaml:"query_scope,omitempty" json:"query_scope,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
	// Actions are ids of batch llm actions (TKT-I2SRNWR) offered as buttons
	// in the board's header. A button runs its action on the cards the board
	// shows, so each must be an llm action with a `batch:` block on the
	// board's entity type, with a label.
	Actions []string `yaml:"actions,omitempty" json:"actions,omitempty"`
}

// KanbanText holds the markdown shown above and below a board. It is embedded
// inline in [Kanban], so its keys sit directly on the board in YAML and JSON.
type KanbanText struct {
	Header string `yaml:"header" json:"header,omitempty"`
	Footer string `yaml:"footer" json:"footer,omitempty"`
}

// KanbanLanes holds the rows of a board and the colors of the cells they form
// with the columns. It is embedded inline in [Kanban], so its keys sit directly
// on the board in YAML and JSON.
type KanbanLanes struct {
	SwimlaneProperty string           `yaml:"swimlane_property,omitempty" json:"swimlane_property,omitempty"`
	Swimlanes        []KanbanSwimlane `yaml:"swimlanes,omitempty" json:"swimlanes,omitempty"`
	// CellColors gives a cell of a swimlane board a background color, keyed
	// by column value and then by lane value, so the board reads as a heat
	// map (TKT-83S9G0Z). See [KanbanCellColor].
	CellColors map[string]map[string]KanbanCellColor `yaml:"cell_colors,omitempty" json:"cell_colors,omitempty"`
}

// KanbanEditing holds what a user can edit from the board: the forms that open
// and create a card, and the controls that add a card or a column in place. It
// is embedded inline in [Kanban], so its keys sit directly on the board in YAML
// and JSON.
type KanbanEditing struct {
	EditForm   string `yaml:"edit_form,omitempty" json:"edit_form,omitempty"`
	CreateForm string `yaml:"create_form,omitempty" json:"create_form,omitempty"`
	// QuickAdd puts a title input at the foot of every column and swimlane
	// cell (TKT-IP4273S). Enter creates a card with the title, the column
	// value and the swimlane value set, through the ordinary create API.
	// Config load refuses it when a create with only those values cannot
	// fill a required property; see validateKanbanQuickAdd.
	QuickAdd bool `yaml:"quick_add,omitempty" json:"quick_add,omitempty"`
	// AddColumn offers a control after the last column that adds a column
	// (TKT-1X5G3BP). A column of an enum board is a value of the column
	// property, so a new one is a config write: the SPA saves it through
	// the Configure API, and only shows the control to a principal who may
	// configure. Config load allows it only on a column_property board
	// whose property declares its own values; see validateKanbanAddColumn.
	AddColumn bool `yaml:"add_column,omitempty" json:"add_column,omitempty"`
}

// Kanban layouts and card styles; "" is the default for both.
const (
	LayoutWall    = "wall"
	CardStyleNote = "note"
)

// KanbanColumnsFrom declares a board whose columns are the targets of a
// single-valued relation on the card type.
//
// OfferedBy names a relation from the page anchor to the same target type.
// On a page tab, the columns are the anchor's targets in `_order_out` order.
// Off a page, or without OfferedBy, the columns are every target, ordered by
// OrderBy (a property of the target type) and then by title.
//
// StyleFrom names an enum property of the target type. Each column takes its
// color from its target's value of that property, through the app styles,
// the same way a relation field's `style_from` colors its badge.
type KanbanColumnsFrom struct {
	Relation  string `yaml:"relation" json:"relation"`
	OfferedBy string `yaml:"offered_by,omitempty" json:"offered_by,omitempty"`
	OrderBy   string `yaml:"order_by,omitempty" json:"order_by,omitempty"`
	StyleFrom string `yaml:"style_from,omitempty" json:"style_from,omitempty"`
}

// KanbanColumn defines a column in the kanban board.
// Icon names an icon from the shared registry to render beside the label
// (see ValidIconNames). It is a NAME, never a glyph: putting an emoji in
// Label works and is left alone, but the SPA will never parse one back out
// of label text — that would silently rewrite what an author typed.
//
// Collapsed starts the column folded to a narrow rail. It is only a default:
// the reader can expand it, and the SPA remembers that choice per board.
type KanbanColumn struct {
	Value     string `yaml:"value" json:"value"`
	Label     string `yaml:"label,omitempty" json:"label,omitempty"`
	Icon      string `yaml:"icon,omitempty" json:"icon,omitempty"`
	Collapsed bool   `yaml:"collapsed,omitempty" json:"collapsed,omitempty"`
}

// KanbanSwimlane defines a swimlane row in the kanban board.
//
// Carries Icon for the same reason KanbanColumn does: identical Value/Label
// shape, rendered the same way, so supporting one and not the other would be
// an arbitrary asymmetry an author would trip over.
type KanbanSwimlane struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	Icon  string `yaml:"icon,omitempty" json:"icon,omitempty"`
}

// KanbanCellColor is one cell's color on a swimlane board. Color is a tone
// (success, warning, error, info, new) or a color name: the vocabulary of a
// dashboard matrix's `colors:`. Label names the color in text, so color is not
// the only cue. A tone without a label shows the tone's translated name; any
// other color requires a label.
//
// In YAML a cell is the color alone (`error`) or a mapping with color and
// label. Class is the style class the server resolves when it serves the
// config; the SPA paints the cell from it.
type KanbanCellColor struct {
	Color string `yaml:"color" json:"color"`
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	Class string `yaml:"-" json:"class,omitempty"`
}

// UnmarshalYAML reads a cell's color as a scalar or as a mapping with only
// `color` and `label`. Any other key is an error rather than dropped, so a
// typo such as `lable:` cannot leave a cell silently unlabeled.
func (c *KanbanCellColor) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		*c = KanbanCellColor{Color: value.Value}
		return nil
	case yaml.MappingNode:
		for i := 0; i+1 < len(value.Content); i += 2 {
			if key := value.Content[i].Value; key != "color" && key != "label" {
				return fmt.Errorf("line %d: cell_colors: unknown key %q in a cell (valid: color, label)",
					value.Content[i].Line, key)
			}
		}
		type plain KanbanCellColor
		var p plain
		if err := value.Decode(&p); err != nil {
			return err
		}
		*c = KanbanCellColor(p)
		return nil
	default:
		return fmt.Errorf("line %d: cell_colors: a cell is a color or a mapping with color and label", value.Line)
	}
}

// KanbanCard defines how cards are displayed on the board.
type KanbanCard struct {
	Title  string            `yaml:"title" json:"title"`
	Fields []KanbanCardField `yaml:"fields,omitempty" json:"fields,omitempty"`
	// Style is "" (the default card) or [CardStyleNote], a sticky note
	// without the card's id.
	Style string `yaml:"style,omitempty" json:"style,omitempty"`
}

// Calendar defines a calendar view: entities carrying a date property laid out
// in a month or week grid, navigable between periods, with drag-to-reschedule
// writing a new date back to the entity.
//
// It is the interactive, in-app sibling of a [Feed], which projects the same
// kind of data to foreign clients as read-only iCalendar. The two are
// deliberately INDEPENDENT types rather than sharing an event-source struct:
// keeping them separate means an incompatible change to either stays cheap
// (operators copy a little config) instead of locking both to one schema.
// Their source field NAMES are identical on purpose, so a single YAML anchor
// can feed both — nested unknown keys are ignored by the decoder, so a shared
// anchor carrying calendar-only keys still parses as a [FeedSource].
//
// Unlike [Kanban] a calendar takes a LIST of sources: showing several entity
// types on one grid is the point of a calendar, whereas a board groups one type
// by one property.
type Calendar struct {
	// Title is the heading shown above the grid. Defaults to the config key.
	Title string `yaml:"title" json:"title"`
	// Header and Footer are admin-authored markdown rendered above and below
	// the grid (sanitized client-side), matching the kanban info regions.
	Header string `yaml:"header,omitempty" json:"header,omitempty"`
	Footer string `yaml:"footer,omitempty" json:"footer,omitempty"`
	// DefaultView is the period shown on first load: "month" or "week". It is
	// normalized at load so the wire value is never empty, which keeps the SPA
	// from having to re-implement the default. A ?view= query param overrides
	// it for a single visit without changing the config.
	DefaultView string `yaml:"default_view,omitempty" json:"default_view"`
	// WeekStart is "monday" (default) or "sunday". There is no correct
	// hardcoded value — Monday is wrong for US users and Sunday for most of
	// Europe — so it is configuration rather than a constant.
	WeekStart string `yaml:"week_start,omitempty" json:"week_start"`
	// Sources are the entity-to-event projections; at least one is required.
	// Events from every source merge into one grid.
	Sources []CalendarSource `yaml:"sources" json:"sources"`
	// Event configures what an event chip displays beyond its title. It is the
	// [KanbanCard] analog. Omitted, a chip shows the source's summary alone.
	Event CalendarEvent `yaml:"event,omitempty" json:"event,omitzero"`
	// DayStart and DayEnd bound the hour axis in week view (defaults "08:00"
	// and "20:00"). A grid rendering all 24 hours at readable density is far
	// taller than a viewport, which buries every daytime event.
	DayStart string `yaml:"day_start,omitempty" json:"day_start"`
	DayEnd   string `yaml:"day_end,omitempty" json:"day_end"`
	// MaxEventsPerDay caps how many chips a month-view day cell renders before
	// collapsing the remainder into an in-place "+N more" (default 4). Without
	// a cap one busy day stretches its whole grid row.
	MaxEventsPerDay int `yaml:"max_events_per_day,omitempty" json:"max_events_per_day"`
	// EditForm names the form opened when an event is clicked; without it the
	// click navigates to the entity page.
	EditForm string `yaml:"edit_form,omitempty" json:"edit_form,omitempty"`
	// CreateForm names the form opened by the "New" button.
	CreateForm string `yaml:"create_form,omitempty" json:"create_form,omitempty"`
	// FilterControls are interactive filters, as on lists and kanbans.
	FilterControls []FilterControl `yaml:"filter_controls,omitempty" json:"filter_controls,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
}

// CalendarEvent configures the content of an event chip — the calendar's
// equivalent of [KanbanCard].
//
// It has no Title field, deliberately: [CalendarSource.Summary] already names
// the title property, and a second way to say the same thing would let a
// calendar and the feed sharing its YAML anchor disagree. Event only ADDS
// fields beneath the title.
//
// Fields live on the calendar rather than per source because resolution is
// best-effort across heterogeneous types: a field naming a property that one
// source's entity type lacks is simply not rendered for that source's events.
// That is deliberately laxer than kanban's strict card validation — a
// multi-type calendar would be nearly unconfigurable if every field had to
// exist on every type.
type CalendarEvent struct {
	// Fields are extra values shown beneath the chip's title, one per line.
	// [KanbanCardField] is shared with kanban cards: the two surfaces render
	// the same thing (a label and a value, routed through the same widgets),
	// so they take the same config rather than two spellings of it.
	Fields []KanbanCardField `yaml:"fields,omitempty" json:"fields,omitempty"`
}

// IsZero reports whether any chip content is configured, so `omitzero` keeps an
// unconfigured Event off the wire.
func (e CalendarEvent) IsZero() bool { return len(e.Fields) == 0 }

// CalendarSource projects entities of one type onto the grid. Its field names
// match [FeedSource] so one YAML anchor can serve a calendar and a feed; the
// differences are that a calendar has no alarm/rrule (export concerns) and adds
// Color (per-source visual distinction, which a merged feed cannot express).
type CalendarSource struct {
	// EntityType is the entity type to project. Required; validated at load.
	// The json tag is "entity" — not "entity_type" — matching List and Kanban,
	// which is what the SPA reads.
	EntityType string `yaml:"entity_type" json:"entity"`
	// Where is a list of filter clauses, all ANDed, in the internal/filter
	// language. Empty selects every entity of the type. There is no OR — use a
	// second source. Evaluated client-side over ACL-scoped rows, as kanban's
	// filters are.
	Where []string `yaml:"where,omitempty" json:"where,omitempty"`
	// Date names the date- or datetime-typed property placing the event on the
	// grid. Required. A date property yields an all-day event; a datetime
	// property yields a timed one. Entities without a value are skipped.
	Date string `yaml:"date" json:"date"`
	// EndDate optionally names the property ending a multi-day or multi-hour
	// event. It must be the SAME KIND as Date — an event is all-day or timed,
	// never a mix.
	EndDate string `yaml:"end_date,omitempty" json:"end_date,omitempty"`
	// Summary names the property used as the event title. Defaults to the
	// entity type's display property.
	Summary string `yaml:"summary,omitempty" json:"summary,omitempty"`
	// Description names an optional property shown in the event detail.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Label names this source in the legend that toggles it on and off.
	// Defaults to the entity type, which is usually what an operator would
	// have typed anyway; set it when one type appears as two sources (the
	// documented way to express OR) and "task" twice would be meaningless.
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	// Color is a named palette token (see ColorNames) distinguishing
	// this source's events. It is a TOKEN, never a CSS literal: a hex value
	// baked into config is unreadable in the dark theme and pins every
	// deployment against future restyling.
	Color string `yaml:"color,omitempty" json:"color,omitempty"`
	// MaxSpan bounds how far back the view looks for events that START before
	// the visible window but extend into it, as an integer number of days
	// (default 31). Only meaningful with EndDate. Events longer than this may
	// not appear; the view surfaces that rather than hiding it, because a
	// silently missing event is worse than a visible caveat.
	MaxSpan int `yaml:"max_span,omitempty" json:"max_span"`
}

// Gantt defines a hierarchical timeline view: entities nested by containment
// relations and laid out against a continuous time axis, with parent spans
// rolled up from their descendants.
//
// The defining constraint is RECURSIVE containment — a project may contain
// sub-projects to unbounded depth — so depth is navigated (drill-down
// re-rooting in the SPA) rather than displayed as ever-deeper indentation.
// Unlike [Calendar], whose data path is the generic list endpoint, a gantt is
// served by a dedicated tree endpoint: the fold over descendants cannot be
// assembled client-side without one relation request per node per level.
type Gantt struct {
	// Title is the heading shown above the chart. Defaults to the config key.
	Title string `yaml:"title" json:"title"`
	// Header and Footer are admin-authored markdown rendered above and below
	// the chart (sanitized client-side), matching the kanban info regions.
	Header string `yaml:"header,omitempty" json:"header,omitempty"`
	Footer string `yaml:"footer,omitempty" json:"footer,omitempty"`
	// Hierarchy lists the relation types traversed parent-to-child, as ONE
	// set: the walk follows any edge whose type appears here and does not
	// care which. A list rather than a single name so a mixed hierarchy
	// (project contains project, project has-epic, epic has-ticket) needs no
	// second mechanism. Required, at least one entry.
	Hierarchy []string `yaml:"hierarchy" json:"hierarchy"`
	// MultiParent says what to do when an entity is contained by more than
	// one parent: "first" (default) renders it once, under the parent whose
	// edge sorts first; "error" refuses the request, for projects that intend
	// a strict tree. The root view checks every entity; a drilled view
	// (?root=) checks only the drilled entity and its descendants, counting
	// all of their visible parents, including parents outside the subtree.
	// An offender elsewhere does not fail the drill. There is deliberately no
	// "duplicate": rendering the same node under two ancestors double-counts
	// every roll-up above it, and the prototype showed the repeated bar reads
	// as two pieces of work.
	MultiParent string `yaml:"multi_parent,omitempty" json:"multi_parent"`
	// OnCycle says what to do when the containment graph loops: "error"
	// (default) refuses the request; "prune" drops the looping component and
	// renders the rest; "mark" renders the component in place and flags it.
	//
	// Three policies rather than two because a loop is not necessarily a data
	// bug — whether "A contains B contains A" is nonsense or a legitimate
	// mutual dependency is a property of the operator's schema, not something
	// this package can know. "error" suits a project that intends a strict
	// tree; "mark" suits one where a loop is expected and should still be
	// legible. Neither is more correct in general, which is why the choice is
	// declared rather than inferred.
	OnCycle string `yaml:"on_cycle,omitempty" json:"on_cycle"`
	// DefaultDepth is how many levels the SPA expands on first load
	// (default 2). Deeper levels stay reachable by drill-down; this only
	// picks the initial view.
	DefaultDepth int `yaml:"default_depth,omitempty" json:"default_depth"`
	// MaxDepth caps how many levels one RESPONSE carries (default 10,
	// matching the view traversal cap), measured from the response's root —
	// the flame-graph semantic. A drilled request (?root=) re-roots the walk,
	// so repeated drilling reaches arbitrary depth while each response stays
	// bounded; this is a payload cap, not a reachability limit. Levels beyond
	// it still fold into their ancestor's rolled span.
	MaxDepth int `yaml:"max_depth,omitempty" json:"max_depth"`
	// MaxNodes caps how many nodes one response may carry (default 2000).
	// Exceeding it sets the response's truncated flag rather than failing.
	MaxNodes int `yaml:"max_nodes,omitempty" json:"max_nodes"`
	// Sources maps an entity TYPE to its date-role properties. Keyed by type
	// rather than a list (unlike [CalendarSource]) because the mapping is
	// necessarily one-per-type: a node's type decides its roles, and two
	// competing mappings for one type would have no resolution rule. A type
	// reached by traversal but absent here still renders — title only, its
	// span purely rolled up from descendants.
	Sources map[string]GanttSource `yaml:"sources" json:"sources"`
	// Tooltip configures extra fields on the hover card, the [KanbanCard]
	// analog. Omitted, the card shows the date spans and breach lines alone.
	Tooltip GanttTooltip `yaml:"tooltip,omitempty" json:"tooltip,omitzero"`
	// FilterControls are interactive filters, as on lists and kanbans.
	FilterControls []FilterControl `yaml:"filter_controls,omitempty" json:"filter_controls,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
}

// GanttTooltip configures the hover card's extra content. [KanbanCardField]
// is shared with kanban cards and calendar chips — the three surfaces render
// the same thing, so they take the same config.
//
// PROPERTY fields only, for now: a field's value is read from the
// already-redacted entity, so field-level `visible:` policy holds for free.
// A RELATION field would put neighbor titles on this wire, which need the
// row-gating the list endpoint does via its include pipeline — a separate
// piece of work, refused at load rather than shipped ungated.
type GanttTooltip struct {
	Fields []KanbanCardField `yaml:"fields,omitempty" json:"fields,omitempty"`
}

// IsZero lets omitzero keep an unconfigured Tooltip off the wire.
func (t GanttTooltip) IsZero() bool { return len(t.Fields) == 0 }

// GanttSource maps one entity type onto the gantt's three date roles. All
// three are independently optional: an entity with only start/end is a plain
// bar; with neither, its span is the envelope of its descendants; a committed
// date alone is a milestone target the rolled span is judged against.
type GanttSource struct {
	// Start and End name date- or datetime-typed properties carrying the
	// entity's OWN declared window. They are kept distinct from the rolled-up
	// envelope on the wire: merging them would silently absorb the case where
	// a child escapes its parent's window, which is the main signal this view
	// exists to surface.
	Start string `yaml:"start,omitempty" json:"start,omitempty"`
	End   string `yaml:"end,omitempty" json:"end,omitempty"`
	// Committed names a date property holding an externally promised
	// deadline. A rolled span ending after it renders as a breach distinct
	// from overrunning the planned window — a broken promise, not merely an
	// internal inconsistency.
	Committed string `yaml:"committed,omitempty" json:"committed,omitempty"`
	// Where is a list of filter clauses, all ANDed, in the internal/filter
	// language, restricting which entities of this type join the tree. A
	// clause that does not parse is a LOAD error — silently skipping one
	// widens the view, which is the wrong failure direction.
	Where []string `yaml:"where,omitempty" json:"where,omitempty"`
	// Label names the property used as the bar label. Defaults to the entity
	// type's display property.
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	// Color is a named palette token (see ColorNames) distinguishing
	// this type's bars. A TOKEN, never a CSS literal, for the same reasons as
	// [CalendarSource.Color].
	Color string `yaml:"color,omitempty" json:"color,omitempty"`
}

// KanbanCardField defines a single field shown on a kanban card.
// A field references either a Property (entity property) or a Relation
// (relation type whose target titles are shown). For relation fields,
// Direction controls whether to show outgoing (default) or incoming edges.
//
// A Relation together with a Property shows that property of each related
// entity instead of its title (TKT-8Z2LT3). Property then names a property of
// the types at the other end of the relation, not of the card's own type.
// Kanban cards only: the board reads the related entities from its gated
// `include=*` fetch, which calendar chips and gantt tooltips do not have.
//
// This is a dedicated type rather than a reuse of ViewSectionField: the
// latter is shared by form relations, side panels, and view sections, and
// widening it would leak card-relation semantics into all of them. An
// existing property-only card field (`- property: X`) unmarshals unchanged
// because Property carries the same yaml tag.
type KanbanCardField struct {
	Property  string    `yaml:"property,omitempty" json:"property,omitempty"`
	Relation  string    `yaml:"relation,omitempty" json:"relation,omitempty"`
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"` // "outgoing" (default) or "incoming"
	// Display "count" shows a relation field as the number of related
	// entities the reader can see, with an icon, instead of their titles.
	// Only valid with Relation; empty shows the titles.
	Display string `yaml:"display,omitempty" json:"display,omitempty"`
	// Comments shows the number of comments on the card's entity. It stands
	// alone: no Property or Relation. The count is served only to a reader
	// who holds `comment:read` across the project (TKT-WA25G2).
	Comments bool `yaml:"comments,omitempty" json:"comments,omitempty"`
	// Busy names a channel type with a session. The card shows an indicator
	// while a channel of that type on its entity is in a state with status
	// working. It stands alone, like Comments, and at most one field of a
	// card may set it (TKT-21G6JS). Its label is hidden unless ShowLabel
	// is true; see [KanbanCardField.LabelShown].
	Busy string `yaml:"busy,omitempty" json:"busy,omitempty"`
	// Label overrides the displayed name. Left empty it is DERIVED from the
	// property or relation name, so an author never restates `assignee` as
	// "Assignee" — only a genuine rename needs writing down.
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	// ShowLabel renders the label before the value. Default true.
	//
	// A pointer so "unset" is distinguishable from "false": a plain bool's zero
	// value would silently turn every label off the moment the key appeared.
	//
	// Set it false where the value already names itself — an enum badge reading
	// "High" gains nothing from a "Priority:" prefix, and space on a card or
	// chip is scarce. Two person fields, by contrast, are indistinguishable
	// without their labels, which is the case this setting exists to serve.
	ShowLabel *bool `yaml:"show_label,omitempty" json:"show_label,omitempty"`
}

// LabelShown reports whether this field's label should render.
// Nil: an unset ShowLabel means true — labels are the safe default, since an
// unlabelled ambiguous value is worse than a redundant one. A busy field is
// the exception and defaults to false: its indicator already names the
// channel type to a screen reader, so a label would say the type twice.
func (f KanbanCardField) LabelShown() bool {
	if f.ShowLabel == nil {
		return f.Busy == ""
	}
	return *f.ShowLabel
}

// DisplayLabel is the label to render: the explicit override when set,
// otherwise the relation or property name it was derived from. A field that
// shows a related entity's property is labeled by the property, the value it
// shows. A busy field is labeled by its channel type.
func (f KanbanCardField) DisplayLabel() string {
	if f.Label != "" {
		return f.Label
	}
	if f.Comments {
		return "comments"
	}
	if f.Busy != "" {
		return f.Busy
	}
	if f.Relation != "" && f.Property == "" {
		return f.Relation
	}
	return f.Property
}

// NavigationEntry defines a sidebar navigation item or a group of items.
// It is a union type: either a direct item (Label + List/Dashboard/Kanban)
// or a group (Group + Items). Nested groups are not supported.
type NavigationEntry struct {
	// Direct item fields
	Label       string       `yaml:"label,omitempty" json:"label,omitempty"`
	List        string       `yaml:"list,omitempty" json:"list,omitempty"`
	Dashboard   DashboardRef `yaml:"dashboard,omitempty" json:"dashboard,omitempty"`
	Kanban      string       `yaml:"kanban,omitempty" json:"kanban,omitempty"`
	NavDataView `yaml:",inline"`
	AppPages    `yaml:",inline"`
	Action      string `yaml:"action,omitempty" json:"action,omitempty"`
	// Document names a STANDALONE document (one with no entity_type) under
	// documents:. Entity-anchored documents cannot appear here — they need
	// an entry id the sidebar has no way to supply. Enforced by
	// validateNavEntry.
	Document string `yaml:"document,omitempty" json:"document,omitempty"`
	// Page names a page under pages:. The entry opens the page on the first
	// tab the principal may see.
	Page string `yaml:"page,omitempty" json:"page,omitempty"`
	// Pile names one of the principal's own piles. The entry opens that pile
	// in the flyout, and the pile is created on first use, so every user gets
	// it without making it. A pile is per user and outside the config, so
	// the name is all the config can say.
	Pile string `yaml:"pile,omitempty" json:"pile,omitempty"`

	NavEntities `yaml:",inline"`

	// Icon overrides the icon derived from the entry's kind. Without it every
	// list entry gets the same list glyph and every board the same board one,
	// so "My Tickets" and "Open Tickets" are visually identical — the sidebar
	// carries no signal beyond its labels. Names come from the shared registry
	// (see ValidIconNames); an unknown one is a load-time error.
	//
	// Action entries have no derived icon at all, so for those this is the
	// only way to get one.
	Icon string `yaml:"icon,omitempty" json:"icon,omitempty"`

	// Permission optionally hides this entry from the sidebar for principals
	// who do not hold the named global ACL permission (TKT-TXDK8U). Empty —
	// the overwhelmingly common case — means the entry is always shown.
	//
	// This is a UX filter, NOT an access control. The entry's target enforces
	// (or does not enforce) exactly what it did before: a hidden list is still
	// reachable by typing its URL, and still returns its normal ACL-scoped
	// rows, which for a principal who may read none of them is an empty list.
	// The point is to keep menu entries a user cannot act on out of their way,
	// not to conceal that they are configured — `/api/v1/_config` still serves
	// the whole navigation tree to everyone (see "The configuration is not a
	// secret; the data is" in the root AGENTS.md).
	//
	// Behavior with no `acl.yaml`: shown. No policy configured means no
	// restrictions, matching the read gate's allow-all posture. Same under
	// `--read-only`, which restricts writes only and so has no permission
	// model to consult — hiding there would remove read surfaces an
	// observe-only principal can use, and would hide them from everyone
	// rather than from non-holders.
	//
	// Not valid on a group entry — a group is a container, not a destination;
	// groups disappear on their own when every child is filtered out.
	Permission string `yaml:"permission,omitempty" json:"permission,omitempty"`

	NavPlacement `yaml:",inline"`

	// Status flags a state of the entry's list on its sidebar row, such as
	// "3 overdue". The rules are tried in order and the first whose count is
	// above zero is shown; see [NavStatusRule].
	//
	// Only a list entry can carry one, because the count is taken over the
	// rows that list shows. A `page:` entry counts over its page's first
	// tab, which must then be a list; see [Config.NavEntryList]. At most [NavStatusMaxRules] rules, since every
	// rule tried is a count over the list on each sidebar refresh. Enforced by
	// validateNavStatus.
	Status []NavStatusRule `yaml:"status,omitempty" json:"status,omitempty"`

	NavGroup `yaml:",inline"`
}

// NavDataView names the calendar, gantt, sankey or record grid a navigation
// entry opens. It is embedded inline in [NavigationEntry], so its keys sit
// directly on the entry in YAML and JSON.
type NavDataView struct {
	Calendar string `yaml:"calendar,omitempty" json:"calendar,omitempty"`
	Gantt    string `yaml:"gantt,omitempty" json:"gantt,omitempty"`
	Sankey   string `yaml:"sankey,omitempty" json:"sankey,omitempty"`
	Grid     string `yaml:"grid,omitempty" json:"grid,omitempty"`
}

// NavEntities holds the keys of an entry that lists the entities of one type:
// the type, which of them, and in what order. It is embedded inline in
// [NavigationEntry], so its keys sit directly on the entry in YAML and JSON.
type NavEntities struct {
	// Entities names an entity type whose members the sidebar lists, one link
	// per entity (TKT-PEKL8L). Only valid inside a group, and without a
	// Label: the entities' display names are the labels.
	//
	// The server serves the definition only; the SPA reads the rows through
	// the ACL-scoped list endpoint, so the sidebar payload stays free of
	// per-principal data.
	Entities string `yaml:"entities,omitempty" json:"entities,omitempty"`

	// QueryScope names a `query_scopes:` entry on the Entities type; empty
	// applies the type's default. Only valid with Entities.
	QueryScope string `yaml:"query_scope,omitempty" json:"query_scope,omitempty"`

	// Sort orders the Entities links; empty falls back to the type's
	// default_sort (see [EffectiveNavSort]). Only valid with Entities.
	Sort []SortSpec `yaml:"sort,omitempty" json:"sort,omitempty"`
}

// NavGroup holds the keys that make a navigation entry a group: its heading and
// the entries in it. It is embedded inline in [NavigationEntry], so its keys sit
// directly on the entry in YAML and JSON.
type NavGroup struct {
	// Group fields
	Group     string            `yaml:"group,omitempty" json:"group,omitempty"`
	Collapsed bool              `yaml:"collapsed,omitempty" json:"collapsed,omitempty"`
	Items     []NavigationEntry `yaml:"items,omitempty" json:"items,omitempty"`

	// ItemsFrom fills a group with one entry per row of a list, such as one
	// entry per active topic. Only on a group, and never together with Items.
	// Enforced by validateNavItemsFrom.
	//
	// The entries are entity titles, so they are data: `/api/v1/_sidebar`
	// carries only the group's key, and the rows come per principal from
	// `/api/v1/_nav_items`.
	//
	// Nil: accepted, means a group with static items.
	ItemsFrom *NavItemsFrom `yaml:"items_from,omitempty" json:"items_from,omitempty"`
}

// NavItemsFrom says which rows fill a generated navigation group. See
// [NavGroup.ItemsFrom].
type NavItemsFrom struct {
	// List names the list whose rows become the entries: the rows that list
	// shows the principal, in its order. Required.
	List string `yaml:"list" json:"list"`
	// Page names an entity page for the list's entity type. Each entry opens
	// that page for its row. Without it an entry opens the entity itself.
	Page string `yaml:"page,omitempty" json:"page,omitempty"`
	// Limit caps the number of entries, from 1 to [NavItemsMaxLimit]. Zero
	// means [NavItemsDefaultLimit].
	Limit int `yaml:"limit,omitempty" json:"limit,omitempty"`
	// Initial puts a letter badge before each entry.
	//
	// Nil: accepted, means no badge.
	Initial *NavItemsInitial `yaml:"initial,omitempty" json:"initial,omitempty"`
	// Create puts an add control on the group's heading. It opens the list's
	// create_form, else the type's create form, and is offered only to a
	// principal who may create the list's type.
	Create bool `yaml:"create,omitempty" json:"create,omitempty"`
	// Status puts a count on each entry: the rows of another list related
	// to the entry. See [NavItemsStatus].
	//
	// Nil: accepted, means no count.
	Status *NavItemsStatus `yaml:"status,omitempty" json:"status,omitempty"`
	// Children puts one level of entries under each entry: the rows of
	// another list related to it. See [NavItemsChildren].
	//
	// Nil: accepted, means a flat group.
	Children *NavItemsChildren `yaml:"children,omitempty" json:"children,omitempty"`
}

// NavItemsChildren is the child level of a generated group: under each
// entry, the rows of List related to the entry through Via. One level only.
type NavItemsChildren struct {
	// List names the list whose rows become child entries, in its order.
	List string `yaml:"list" json:"list"`
	// Via is the relation between a child row and its parent row.
	Via string `yaml:"via" json:"via"`
	// Direction is from the child row's side, inferred when left out.
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
	// Page names an entity page for the child list's type.
	Page string `yaml:"page,omitempty" json:"page,omitempty"`
	// Limit caps the children per parent, as [NavItemsFrom.Limit] does.
	Limit int `yaml:"limit,omitempty" json:"limit,omitempty"`
	// Status puts a count on each child entry.
	//
	// Nil: accepted, means no count.
	Status *NavItemsStatus `yaml:"status,omitempty" json:"status,omitempty"`
}

// EffectiveLimit returns Limit, or [NavItemsDefaultLimit] when it is zero.
func (c NavItemsChildren) EffectiveLimit() int {
	if c.Limit == 0 {
		return NavItemsDefaultLimit
	}
	return c.Limit
}

// NavItemsStatus is the count on a generated entry: the number of rows of
// List (its filters, scope, `condition:` and read gate) related to the entry
// through Via. A zero count shows nothing. The counted list's own condition
// decides what counts, so there are no per-rule conditions.
type NavItemsStatus struct {
	List string `yaml:"list" json:"list"`
	Via  string `yaml:"via" json:"via"`
	// Direction is from the counted row's side, inferred when left out.
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
	// Tone is one of the NavStatusTone* values.
	Tone string `yaml:"tone" json:"tone"`
	// Label is the marker's text; {count} is the one variable.
	Label string `yaml:"label" json:"label"`
}

// NavItemsInitial says where an entry's letter badge comes from: the first
// letter of one of the row's properties, or the first letter of the title of
// an entity related to the row, such as its owner. Exactly one of Property
// and Relation is set.
type NavItemsInitial struct {
	Property string `yaml:"property,omitempty" json:"property,omitempty"`
	Relation string `yaml:"relation,omitempty" json:"relation,omitempty"`
	// Direction is from the row's point of view: incoming means the related
	// entity points at the row. Left out, it is inferred from the metamodel.
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
}

// ResolvedDirection returns the direction of a relation initial, inferred
// from the metamodel when the config leaves it out. rowType is the list's
// entity type. An ambiguous relation is a load error, so on a validated
// config the inferred answer is the only one.
func (i NavItemsInitial) ResolvedDirection(rowType string, meta *metamodel.Metamodel) Direction {
	if i.Direction != "" {
		return i.Direction
	}
	dir, _ := InferDirection(rowType, i.Relation, meta)
	return dir
}

// Bounds of [NavItemsFrom.Limit]. Every entry is a sidebar row, so the cap
// keeps a generated group short enough to scan.
const (
	NavItemsDefaultLimit = 20
	NavItemsMaxLimit     = 50
)

// EffectiveLimit returns Limit, or [NavItemsDefaultLimit] when it is zero.
func (f NavItemsFrom) EffectiveLimit() int {
	if f.Limit == 0 {
		return NavItemsDefaultLimit
	}
	return f.Limit
}

// Values of [NavPlacement.Open].
const (
	NavOpenPage   = "page"
	NavOpenFlyout = "flyout"
)

// NavWeightMain is the one value of [NavPlacement.Weight]; NavMainMax
// is the most main entries a navigation tree may have, as many as a phone
// shows as tabs.
const (
	NavWeightMain = "main"
	NavMainMax    = 3
)

// NavStatusRule is one rule of a navigation entry's `status:`.
//
// The count is the number of rows the entry's list shows (its ACL row gate,
// query scope, static filters and `condition:`) that also satisfy
// Condition. An empty Condition counts every row the list shows.
//
// Counts are per principal and served by `/api/v1/_nav_status`, never in the
// sidebar config, which stays the same for every principal.
type NavStatusRule struct {
	// Tone is one of the NavStatusTone* values. The client decides the glyph
	// and color, so every entry flagged the same way looks the same.
	Tone string `yaml:"tone" json:"tone"`
	// Label is what the indicator says, for a screen reader and a tooltip.
	// `{count}` is replaced by the count; no other value is interpolated, so
	// a label can never carry entity content.
	Label string `yaml:"label" json:"label"`
	// Condition is a predicate expression over the list's entity type, the
	// same language as a list `condition:`, compiled at config load.
	Condition string `yaml:"condition,omitempty" json:"condition,omitempty"`
}

// Values of [NavStatusRule.Tone], matching the component library's
// NavItemTone.
const (
	NavStatusToneNew     = "new"
	NavStatusToneInfo    = "info"
	NavStatusToneWarning = "warning"
	NavStatusToneError   = "error"
	NavStatusToneSuccess = "success"
)

// NavStatusMaxRules bounds [NavigationEntry.Status]: each rule tried is one
// count over the entry's list on every sidebar refresh.
const NavStatusMaxRules = 3

// NavStatusEntry is a navigation entry that declares `status:`, with the key
// the sidebar and `/api/v1/_nav_status` use to name it and the id of the
// space whose navigation holds it ("" for the top-level navigation).
type NavStatusEntry struct {
	Key   string
	Space string
	// List is the list the rules count over: [Config.NavEntryList] of Entry.
	List  string
	Entry NavigationEntry
}

// NavStatusEntries returns every navigation entry that declares `status:`, in
// config order, across the top-level navigation and every space.
//
// The key is the entry's position in its navigation tree: "2" for the third
// top-level entry, "2.0" for the first item of that group. Inside a space the
// key starts with the space id and a colon: "crm:2.0". It is derived from the
// config alone, so the sidebar and the status endpoint agree on it for a
// given config without either telling the other, and it names no data.
func NavStatusEntries(cfg *Config) []NavStatusEntry {
	var out []NavStatusEntry
	for _, tree := range NavigationTrees(cfg) {
		var walk func(entries []NavigationEntry, parent string)
		walk = func(entries []NavigationEntry, parent string) {
			for i, e := range entries {
				var key string
				if parent == "" {
					key = NavStatusRootKey(tree.Space, i)
				} else {
					key = NavStatusKey(parent, i)
				}
				if len(e.Status) > 0 {
					out = append(out, NavStatusEntry{Key: key, Space: tree.Space, List: cfg.NavEntryList(e), Entry: e})
				}
				if e.IsGroup() {
					walk(e.Items, key)
				}
			}
		}
		walk(tree.Entries, "")
	}
	return out
}

// NavItemsFromEntry is a navigation group that declares `items_from:`, with
// its key and the id of the space whose navigation holds it ("" for the
// top-level navigation). The key has the shape of a status key (see
// [NavStatusEntries]).
type NavItemsFromEntry struct {
	Key   string
	Space string
	Entry NavigationEntry
}

// NavItemsFromEntries returns every navigation group that declares
// `items_from:`, in config order, across the top-level navigation and every
// space. A group sits at the top level of its tree, since groups do not nest.
func NavItemsFromEntries(cfg *Config) []NavItemsFromEntry {
	var out []NavItemsFromEntry
	for _, tree := range NavigationTrees(cfg) {
		for i, e := range tree.Entries {
			if e.IsGroup() && e.ItemsFrom != nil {
				out = append(out, NavItemsFromEntry{Key: NavStatusRootKey(tree.Space, i), Space: tree.Space, Entry: e})
			}
		}
	}
	return out
}

// NavStatusRootKey returns the key of the index'th top-level entry of a
// navigation tree: the space id ("" for the top-level navigation), a colon
// when there is one, and the index. See [NavStatusEntries].
func NavStatusRootKey(space string, index int) string {
	if space == "" {
		return strconv.Itoa(index)
	}
	return space + ":" + strconv.Itoa(index)
}

// NavStatusKey returns the key of the index'th entry under parent. See
// [NavStatusEntries].
func NavStatusKey(parent string, index int) string {
	if parent == "" {
		return strconv.Itoa(index)
	}
	return parent + "." + strconv.Itoa(index)
}

// NavStatusConditionID names one rule's compiled condition in the view
// condition lookup: the entry key and the rule's index.
func NavStatusConditionID(key string, rule int) string {
	return key + "#" + strconv.Itoa(rule)
}

// IsGroup returns true if this entry is a navigation group.
func (n NavigationEntry) IsGroup() bool {
	return n.Group != ""
}

// UserDefaults holds user-configurable default values for entity creation,
// persisted in .rela/user-defaults.yaml.
type UserDefaults struct {
	Defaults         map[string]string `yaml:"defaults,omitempty"`
	RelationDefaults map[string]string `yaml:"relation_defaults,omitempty"`
	Overrides        []DefaultOverride `yaml:"overrides,omitempty"`
}

// DefaultOverride defines property and relation defaults for specific entity types.
type DefaultOverride struct {
	Types            []string          `yaml:"entity_types"`
	Defaults         map[string]string `yaml:"defaults,omitempty"`
	RelationDefaults map[string]string `yaml:"relation_defaults,omitempty"`
}

// ResolvePropertyDefault returns the best default value for a property on the given entity type.
// It checks overrides first (first matching), then global defaults.
func (ud *UserDefaults) ResolvePropertyDefault(entityType, property string) string {
	if ud == nil {
		return ""
	}
	for _, o := range ud.Overrides {
		for _, t := range o.Types {
			if t == entityType {
				if val, ok := o.Defaults[property]; ok {
					return val
				}
			}
		}
	}
	if val, ok := ud.Defaults[property]; ok {
		return val
	}
	return ""
}

// ResolveRelationDefault returns the best default target for a relation on the given entity type.
// It checks overrides first (first matching), then global relation defaults.
func (ud *UserDefaults) ResolveRelationDefault(entityType, relation string) string {
	if ud == nil {
		return ""
	}
	for _, o := range ud.Overrides {
		for _, t := range o.Types {
			if t == entityType {
				if val, ok := o.RelationDefaults[relation]; ok {
					return val
				}
			}
		}
	}
	if val, ok := ud.RelationDefaults[relation]; ok {
		return val
	}
	return ""
}

// DashboardConfig defines a dashboard page with query-driven cards.
//
// A dashboard with EntityType is an entity dashboard: it counts over what one
// entity, the anchor, is related to. It is shown only as a `scope: root` tab
// of an entity page of that type, which supplies the anchor, and each of its
// cards names the relation it narrows by (see [DashboardCard.Scope]). Like an
// entity-anchored document, it cannot be a navigation entry: a sidebar entry
// has no anchor to give it.
type DashboardConfig struct {
	Title       string          `yaml:"title" json:"title"`
	Description string          `yaml:"description" json:"description,omitempty"`
	Cards       []DashboardCard `yaml:"cards" json:"cards"`
	// EntityType makes this an entity dashboard for entities of that type.
	// Only under `dashboards:`; the default dashboard has no anchor.
	EntityType string `yaml:"entity_type,omitempty" json:"entity_type,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
	// Validation shows or hides the validation card, which summarizes the
	// project-wide analysis (TKT-31822PN). The zero value shows it, as
	// before the key existed. Not allowed on an entity dashboard, which
	// never shows the card. See [ChromeToggle].
	Validation ChromeToggle `yaml:"validation,omitempty" json:"validation,omitzero"`
}

// DashboardCard defines a single card on the dashboard. Its rows come from a
// configured list (`list:`) or from a search query (`query:`); exactly one is
// set.
type DashboardCard struct {
	Title string `yaml:"title" json:"title"`
	// List names a `lists:` entry. The card shows exactly the rows that list
	// shows the same principal, and the server computes its value
	// (/api/v1/_dashboard/card). Matrix and ratio cards require it.
	List string `yaml:"list,omitempty" json:"list,omitempty"`
	// Query is a search query the SPA runs through /api/v1/_search.
	Query   string `yaml:"query,omitempty" json:"query,omitempty"`
	Display string `yaml:"display" json:"display"` // count, table, breakdown, matrix, ratio, sum, avg, min, max, line
	GroupBy string `yaml:"group_by,omitempty" json:"group_by,omitempty"`
	// Property is the property a sum, avg, min or max card folds over the
	// list's rows. sum and avg need an integer or decimal property; min and
	// max also take a date or datetime. A roll-up property is allowed.
	Property string       `yaml:"property,omitempty" json:"property,omitempty"`
	Columns  []ListColumn `yaml:"columns,omitempty" json:"columns,omitempty"`
	Sort     []SortSpec   `yaml:"sort,omitempty" json:"sort,omitempty"`
	Limit    int          `yaml:"limit,omitempty" json:"limit,omitempty"`

	CardMatrix `yaml:",inline"`
	// Match names a query scope on the list's type. A ratio card shows how
	// many of the list's rows it matches.
	Match string `yaml:"match,omitempty" json:"match,omitempty"`

	// Width is how much of the dashboard row the tile takes (TKT-H21TYS):
	// "normal" (one cell; also when empty), "wide" (two columns, or the whole
	// row when the grid has fewer) or "full" (the whole row). It is a named
	// size, not a column count, because the grid's column count follows the
	// viewport, which the operator cannot know.
	Width string `yaml:"width,omitempty" json:"width,omitempty"`

	// HideEmpty leaves the card off the dashboard when its list or query
	// has no rows for the reader. A card that failed to load still shows,
	// so an error is not mistaken for "nothing to show". Refused on a line
	// card, which has no rows. A UX filter, like Permission: the card's
	// rows are ACL-gated either way.
	HideEmpty bool `yaml:"hide_empty,omitempty" json:"hide_empty,omitempty"`

	// Permission optionally hides this card from the dashboard for principals
	// who do not hold the named global ACL permission (TKT-53KICM). Empty —
	// the overwhelmingly common case — means the card is always shown.
	//
	// This is a UX filter, NOT an access control, exactly as on
	// [NavigationEntry.Permission]. The card's query runs through the
	// ACL-scoped search path either way, so a principal who may read none of
	// the matching entities already sees a card reading 0 or an empty table.
	// Hiding it removes a useless tile; it does not conceal that the card is
	// configured — `/api/v1/_config` still serves the whole `dashboard:` block
	// to everyone (see "The configuration is not a secret; the data is" in the
	// root AGENTS.md). Only `/api/v1/_dashboard` is filtered.
	//
	// Behavior with no `acl.yaml`: shown. No policy configured means no
	// restrictions. Same under `--read-only`, which restricts writes only and
	// so has no permission model to consult — hiding there would remove read
	// surfaces an observe-only principal can use, and would hide them from
	// everyone rather than from non-holders.
	Permission string `yaml:"permission,omitempty" json:"permission,omitempty"`

	// Scope narrows the card to the rows the dashboard's anchor reaches over
	// a relation, written `scope: {relation, direction}` as on a list tab of
	// an entity page. Required on every card of an entity dashboard, and
	// refused on any other dashboard.
	//
	// Nil: accepted on a dashboard without entity_type, where it means
	// "unscoped".
	Scope *PageTabScope `yaml:"scope,omitempty" json:"scope,omitempty"`

	// Records makes the card a trend chart over stored records
	// (TKT-RK810V7): `display: line` with no list: or query:. The SPA reads
	// /api/v1/_records/{type}/_aggregate, which folds only the owners the
	// reader may read.
	//
	// Nil: accepted; the card then reads a list: or a query:.
	Records *DashboardRecords `yaml:"records,omitempty" json:"records,omitempty"`
}

// CardMatrix holds the keys of a matrix card: the properties of its two axes,
// their titles and order, and how its cells are colored. It is embedded inline
// in [DashboardCard], so its keys sit directly on the card in YAML and JSON.
type CardMatrix struct {
	// Rows and MatrixColumns name the properties a matrix card counts by. In
	// YAML the column axis is `columns: <property>`; a sequence under the same
	// key is a table card's column list (see UnmarshalYAML).
	Rows          string `yaml:"rows,omitempty" json:"rows,omitempty"`
	MatrixColumns string `yaml:"-" json:"matrix_columns,omitempty"`
	// ToneBy names an enum property whose most severe value colors a matrix
	// cell. Severity is the declared order: the last value is the most severe.
	ToneBy string `yaml:"tone_by,omitempty" json:"tone_by,omitempty"`
	// Colors maps a ToneBy value to a tone (success, warning, error, info,
	// new) or a palette color name.
	Colors map[string]string `yaml:"colors,omitempty" json:"colors,omitempty"`
	// RowsLabel and ColumnsLabel title a matrix card's axes. Empty means the
	// property's schema label, or its name when it has none (TKT-BRAM1A).
	RowsLabel    string `yaml:"rows_label,omitempty" json:"rows_label,omitempty"`
	ColumnsLabel string `yaml:"columns_label,omitempty" json:"columns_label,omitempty"`
	// RowsOrder and ColumnsOrder are `asc` (the default) or `desc`. Desc
	// reverses an axis, so the highest value of an integer, or the last
	// declared value of an enum, comes first.
	RowsOrder    string `yaml:"rows_order,omitempty" json:"rows_order,omitempty"`
	ColumnsOrder string `yaml:"columns_order,omitempty" json:"columns_order,omitempty"`
}

// DashboardRecords is the source of a `display: line` card: one series per
// owner, folded per time bucket.
type DashboardRecords struct {
	// Type is a record type declared under records: in the schema.
	Type string `yaml:"type" json:"type"`
	// Owners are the entity ids whose rows the chart shows, one line each.
	Owners []string `yaml:"owners" json:"owners"`
	// Field is the integer or decimal field to fold. Required unless Stat is
	// count.
	Field string `yaml:"field,omitempty" json:"field,omitempty"`
	// Bucket is hour, day, week or month. Empty means month.
	Bucket string `yaml:"bucket,omitempty" json:"bucket,omitempty"`
	// Range is how far back the chart reaches, such as 365d or 48h. Empty
	// means every stored row.
	Range string `yaml:"range,omitempty" json:"range,omitempty"`
	// Stat is the value each point shows: avg, sum, min, max, latest or
	// count. Empty means latest.
	Stat string `yaml:"stat,omitempty" json:"stat,omitempty"`
}

// ViewConfig defines a detailed entity view with traversal and sections.
type ViewConfig struct {
	Title    string         `yaml:"title" json:"title"`
	Entry    ViewEntry      `yaml:"entry" json:"entry"`
	Traverse []ViewTraverse `yaml:"traverse" json:"traverse"`
	Sections []ViewSection  `yaml:"sections" json:"sections"`
	// ExportRender is an optional Lua script (relative path under scripts/, e.g.
	// "docs/book_card.lua") that renders this entity type for EXPORT. When set,
	// "Export as PDF/ODT" on an entity of this type routes through the script
	// instead of the built-in property renderer, so an operator fully controls
	// the exported document. The script runs in document mode (rela.document.*)
	// through the same ACL-gated path as documents:, and its stdout is the
	// markdown fed to the transform. Empty → built-in renderer.
	ExportRender string `yaml:"export_render,omitempty" json:"export_render,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
}

// ViewEntry specifies the entry entity type for a view.
type ViewEntry struct {
	Type string `yaml:"type" json:"type"`
}

// ViewTraverse defines a graph traversal rule for collecting related entities.
type ViewTraverse struct {
	From           string `yaml:"from" json:"from"`
	Follow         string `yaml:"follow,omitempty" json:"follow,omitempty"`
	FollowIncoming string `yaml:"follow_incoming,omitempty" json:"follow_incoming,omitempty"`
	CollectAs      string `yaml:"collect_as" json:"collect_as"`
	Recursive      bool   `yaml:"recursive,omitempty" json:"recursive,omitempty"`
	MaxDepth       int    `yaml:"max_depth,omitempty" json:"max_depth,omitempty"`
	Where          string `yaml:"where,omitempty" json:"where,omitempty"`

	// Condition is a predicate expression ANDed with Where, for a rule Where
	// cannot express: `and`/`or`, grouping, negation and the date functions.
	// `entity.type` names the entity type, so one step can keep, say, the
	// unfinished tasks and every project.
	//
	// A separate key from Where for the reason [List.Condition] gives: the
	// two syntaxes overlap without erroring, so the key declares the dialect.
	//
	// Compiled at config load (conditionlint.CompileViewConditions) once per
	// entity type the step can collect after a `where:` on `type`
	// ([TraverseConditionTypes]). `rela validate` refuses a condition that
	// does not compile; the server logs it and the view fails. Evaluated against
	// the redacted entity, like a list condition. `related(...)` is refused:
	// the step runs inside the view's fixpoint loop.
	Condition string `yaml:"condition,omitempty" json:"condition,omitempty"`

	// MentionedBy collects the entities whose body mentions the entry, in
	// place of following a relation (TKT-HF0D5W). It takes `from: entry`
	// only, and no `follow`, `follow_incoming`, `recursive` or `max_depth`.
	//
	// The step reads the backlink index once per view, not once per fixpoint
	// pass, and collects at most [MentionedByStepLimit] sources in id order.
	// `where:` narrows while collecting, so the cap counts matching sources.
	// A source the principal cannot read is never collected.
	MentionedBy bool `yaml:"mentioned_by,omitempty" json:"mentioned_by,omitempty"`
}

// MentionedByStepLimit caps the sources one `mentioned_by` traverse step
// collects. It matches the largest page the mentioned-by endpoint serves.
const MentionedByStepLimit = 200

// Render modes for view section fields (TKT-HOIX1). A field renders as a
// view-oriented display value unless it opts in to inline editing.
//
// RenderInput is an opt-in to *presentation*, not a grant: the ACL verdict
// still decides writability, so `render: input` on a read-only field renders
// display. Config can downgrade an editable field, never upgrade a
// read-only one.
const (
	RenderDisplay = "display"
	RenderInput   = "input"
)

// ViewSection defines a section within a view.
//
// Render sets the default render mode for this section's fields; an
// individual field's own Render overrides it. Empty means RenderDisplay.
type ViewSection struct {
	Heading      string             `yaml:"heading,omitempty" json:"heading,omitempty"`
	Source       string             `yaml:"source" json:"source"`
	Display      string             `yaml:"display" json:"display"`
	Render       string             `yaml:"render,omitempty" json:"render,omitempty"`
	Fields       []ViewSectionField `yaml:"fields,omitempty" json:"fields,omitempty"`
	Columns      []ListColumn       `yaml:"columns,omitempty" json:"columns,omitempty"`
	GroupBy      string             `yaml:"group_by,omitempty" json:"group_by,omitempty"`
	EmptyMessage string             `yaml:"empty_message,omitempty" json:"empty_message,omitempty"`
	Link         string             `yaml:"link,omitempty" json:"link,omitempty"`

	// SectionPresentation holds the keys that leave the section, parts of its
	// rows, or its empty fields out of the page: hide_empty, permission,
	// hide_type, hide_id and hide_empty_fields.
	SectionPresentation `yaml:",inline"`

	// Children names a SECOND collection to nest under each row of Source,
	// making this section two levels deep. Required by `display: nested` and
	// meaningless without it.
	//
	// The nesting comes from the traverse rules, not from this key: the rule
	// that collected Children must have walked FROM the bucket named by
	// Source, so `{from: epics, follow: has-task, collect_as: tasks}` is what
	// puts a task under its epic. This key only says which of the collected
	// buckets is the child level — which is why no separate `hierarchy:`
	// declaration is needed here, unlike [Gantt].
	Children string `yaml:"children,omitempty" json:"children,omitempty"`

	// ParentColumns and ChildColumns are the columns a `display: nested`
	// section renders, keyed by entity type WITHIN each level.
	//
	// Level first, then type, because both axes vary independently and only
	// this order expresses both. A relation may reach several types, so each
	// level needs a per-type map (`children:` reaching task AND bug is the
	// common case — 15 of 47 relations in rela's own schema declare more than
	// one `to:` type). And a self-referential containment puts ONE type at
	// both levels, where a group row wants a summary and its children want
	// detail — which a type-keyed map alone cannot say.
	//
	// A type absent from its level's map renders title and id only. That is
	// the same "absent means default, not error" rule [Gantt.Sources] uses,
	// so adding a type to a relation never breaks an existing view.
	//
	// Deliberately NOT [ViewSection.Columns]: that is a flat list shared with
	// `display: table`, and a section cannot be both shapes at once. A
	// `columns:` on a nested section is refused at load rather than silently
	// ignored.
	ParentColumns map[string][]ListColumn `yaml:"parent_columns,omitempty" json:"parent_columns,omitempty"`
	ChildColumns  map[string][]ListColumn `yaml:"child_columns,omitempty" json:"child_columns,omitempty"`

	// FieldsByType and ColumnsByType give a FLAT section per-type
	// definitions, for a collection that holds several entity types: the
	// sources of a `mentioned_by` step, or a relation with several `to:`
	// types (TKT-HF0D5W). Each row uses its own type's list. A type absent
	// from the map uses Fields or Columns.
	//
	// FieldsByType serves `list`, `cards`, `content` and `properties`.
	// ColumnsByType serves `table`, which then renders one group per type,
	// each with its own header; it cannot be combined with `group_by`, and
	// Columns is required when the map does not cover every type the
	// collection can hold. The same key/property rules as ParentColumns apply.
	FieldsByType  map[string][]ViewSectionField `yaml:"fields_by_type,omitempty" json:"fields_by_type,omitempty"`
	ColumnsByType map[string][]ListColumn       `yaml:"columns_by_type,omitempty" json:"columns_by_type,omitempty"`

	// Create opts this section into offering a "create related entity" button
	// (TKT-R4BMJM). Nil — the default, and what every auto-generated view emits
	// — means the section is read-only, which is TKT-651W's invariant.
	//
	// Opt-IN is the whole point. TKT-651W deliberately stripped add affordances
	// from the entity-detail view because "editing the graph from inside a read
	// view blurs the line between viewing and editing", and this key narrows
	// that rule to "read-only unless an operator explicitly asks otherwise"
	// rather than reversing it. A section that says nothing keeps saying
	// nothing, so no existing deployment grows a button on upgrade.
	Create *SectionCreate `yaml:"create,omitempty" json:"create,omitempty"`

	// Totals lists properties of the view's entry, shown under a
	// `display: table` section as a block of label/value lines
	// (TKT-4Q2EIVZ), typically `rollup:` properties summing the rows. Only
	// the names travel with the section: the values are the entry's own,
	// already gated for the reader, so a total never folds a hidden row.
	Totals []SectionTotal `yaml:"totals,omitempty" json:"totals,omitempty"`

	// Sort orders a FLAT section's rows (`list`, `table`, `cards`).
	// ParentSort and ChildSort order each level of a `display: nested`
	// section. The keys are mutually exclusive by display, and using the
	// wrong one is refused at load rather than ignored (TKT-9OFGH4).
	//
	// Three keys rather than one, for the reason [ViewSection.ParentColumns]
	// gives: a nested section holds two collections at two levels, with
	// independent types, so a single `sort:` could only pick a level by
	// convention. `columns:` faced the same choice and split; this follows it,
	// and an author who already knows parent_columns/child_columns knows these.
	//
	// Enum properties order by their DECLARED value order, so
	// `sort: [{property: status}]` on a workflow enum reads in workflow order
	// rather than alphabetically. Everything else compares byte-wise on the
	// stored text — see [filter.QuerySort] for why that is the rule.
	//
	// Sorting happens BEFORE the row caps, so the rows that survive are the
	// top-sorted ones rather than whichever the traversal reached first.
	Sort       []SortSpec `yaml:"sort,omitempty" json:"sort,omitempty"`
	ParentSort []SortSpec `yaml:"parent_sort,omitempty" json:"parent_sort,omitempty"`
	ChildSort  []SortSpec `yaml:"child_sort,omitempty" json:"child_sort,omitempty"`
}

// SectionPresentation groups the inline parts of a [ViewSection] that leave
// things out of the page. It is embedded inline, so its keys sit directly on
// the section in YAML and JSON.
type SectionPresentation struct {
	// SectionVisibility holds the keys that leave the section out of the page
	// for some readers: hide_empty and permission.
	SectionVisibility `yaml:",inline"`

	// SectionRowParts holds the keys that leave parts off each row:
	// hide_type and hide_id.
	SectionRowParts `yaml:",inline"`

	// HideEmptyFields asks the entity page to leave out the fields that have
	// no value, with a toggle to show them. Only on a `display: properties`
	// section with `source: entry`. The edit form still shows every field.
	// Presentation only: every field is still sent, and the client decides.
	HideEmptyFields bool `yaml:"hide_empty_fields,omitempty" json:"hide_empty_fields,omitempty"`
}

// SectionRowParts is the part of a [ViewSection] that leaves the entity type
// label and the entity ID off its rows. It is embedded inline, so its keys sit
// directly on the section in YAML and JSON.
//
// HideType applies to `list`, `cards` and `content` rows; HideID also to
// `nested` rows, which show no type. False keeps the label and ID, so no
// existing project changes. Presentation only, not access control: the type
// and ID stay in the link and in the API. A row with no title still shows its
// ID, so the row stays identifiable.
type SectionRowParts struct {
	HideType bool `yaml:"hide_type,omitempty" json:"hide_type,omitempty"`
	HideID   bool `yaml:"hide_id,omitempty" json:"hide_id,omitempty"`
}

// SectionVisibility is the part of a [ViewSection] that decides whether the
// entity page shows the section at all. It is embedded inline, so its keys
// sit directly on the section in YAML and JSON.
type SectionVisibility struct {
	// HideEmpty leaves the whole section, heading included, out of the view
	// when its source collection is empty (TKT-JT101B). False keeps the default: an empty
	// section renders its EmptyMessage (or "No items").
	//
	// Validation refuses it in three places where hiding would be wrong
	// rather than merely unusual (see validateSectionHideEmpty):
	//   - with EmptyMessage, which only ever shows on an empty section;
	//   - with Create, whose button would vanish exactly when the section is
	//     empty, which is when it is most needed;
	//   - on a section whose source is the entry, which is never "empty",
	//     or that has no source.
	//
	// A side-panel section refuses it too: that path never omits sections,
	// and its Add and Link buttons would disappear with an empty section.
	HideEmpty bool `yaml:"hide_empty,omitempty" json:"hide_empty,omitempty"`

	// Permission optionally leaves the section, heading included, out of the
	// entity page for principals who do not hold the named global ACL
	// permission. Empty means the section is always shown.
	//
	// This is a UX filter, not an access control, exactly as on
	// [NavigationEntry.Permission] and [DashboardCard.Permission]. The
	// section's rows are row-gated and its field values are redacted by
	// `visible:` whether it shows or not, and `/api/v1/_config` still serves
	// the section to everyone ("The configuration is not a secret; the data
	// is" in the root AGENTS.md). Hiding it only removes a section the reader
	// has no use for.
	//
	// A side-panel section refuses it, as it refuses HideEmpty: that path never
	// omits sections.
	Permission string `yaml:"permission,omitempty" json:"permission,omitempty"`
}

// SectionTotal is one line of a section's [ViewSection.Totals].
type SectionTotal struct {
	// Property names a property of the view's entry type.
	Property string `yaml:"property" json:"property"`
	// Label overrides the property's own label.
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	// Emphasis marks the line that matters most, such as a grand total.
	Emphasis bool `yaml:"emphasis,omitempty" json:"emphasis,omitempty"`
}

// SectionCreate declares HOW a section's create-related affordance behaves.
//
// It never declares WHICH types are offered. That stays derived — a type is
// offered when the section's relation reaches it, a create form resolves for
// it, and the principal may create it (TKT-OMUD56's settled rule: the offer is
// computed, not declared, so it cannot drift from ACL or from the registered
// forms). Consequently this struct has no allowlist field, and adding one would
// reintroduce exactly the drift that rule exists to prevent.
//
// Nil: accepted — a nil *SectionCreate means the section is read-only.
type SectionCreate struct {
	// In places the button: "section" (a button on the section header),
	// "header" (an entry in the page-header menu), or both. Empty means
	// [SectionCreateInSection].
	//
	// The header menu is assembled as the union of sections that opted in,
	// because a section learns its relation only from the `traverse:` rule that
	// filled it — so sections are the only place that mapping exists.
	In []string `yaml:"in,omitempty" json:"in,omitempty"`

	// Flow selects the create experience: [SectionCreateFlowModal] (default)
	// keeps the user on the detail page; [SectionCreateFlowPage] navigates to
	// the full create form and returns to the originating entity on submit.
	//
	// Deliberately relation-wide rather than per-type: a flow is a UI choice
	// and is type-independent, so one type opening a modal while its sibling
	// navigates would read as a bug rather than as configuration.
	Flow string `yaml:"flow,omitempty" json:"flow,omitempty"`

	// Types carries per-target-type overrides, keyed by entity type.
	//
	// Keyed by type because a template variant only exists per type: a
	// heterogeneous relation (`to: [task, bug]`) has no single meaningful
	// template. A type absent from the map still gets a button, just with no
	// preset template — the same "absent means default, not error" rule
	// [ViewSection.ParentColumns] uses.
	Types map[string]SectionCreateTarget `yaml:"types,omitempty" json:"types,omitempty"`
}

// SectionOriginRelation resolves the relation that filled a section, plus the
// role a NEWLY created entity would take in it ("to" when the section was
// collected by following outgoing edges from the entry, "from" for incoming).
//
// ok is false when no single relation can be attributed to the section, which
// is the case for `source: entry`, a `recursive:` rule, and any rule whose
// `from:` is another collected bucket rather than the entry. Those sections must
// get no create affordance: guessing a relation would link the new entity to the
// wrong peer, which is worse than offering nothing.
//
// Shared by load-time validation and the runtime resolver so the two cannot
// disagree about which sections are eligible.
func SectionOriginRelation(view ViewConfig, section ViewSection) (relation, linkAs string, ok bool) {
	if section.Source == "" || section.Source == "entry" {
		return "", "", false
	}
	for _, rule := range view.Traverse {
		if rule.CollectAs != section.Source || rule.From != "entry" {
			continue
		}
		if rule.Recursive {
			// A recursive rule collects entities at arbitrary depth, so the
			// entry is not the peer of every row and there is no one edge to
			// pre-set.
			return "", "", false
		}
		if rule.FollowIncoming != "" {
			return rule.FollowIncoming, "from", true
		}
		if rule.Follow != "" {
			return rule.Follow, "to", true
		}
		return "", "", false
	}
	return "", "", false
}

// SectionCreateTarget carries the per-entity-type overrides of a [SectionCreate].
type SectionCreateTarget struct {
	// Template names an entity template variant to preselect in the opened
	// form (`templates/entities/<type>--<variant>.md`). Empty means the form's
	// own default.
	Template string `yaml:"template,omitempty" json:"template,omitempty"`
}

// Placement values for [SectionCreate.In].
const (
	SectionCreateInSection = "section"
	SectionCreateInHeader  = "header"
)

// Flow values for [SectionCreate.Flow].
const (
	SectionCreateFlowModal = "modal"
	SectionCreateFlowPage  = "page"
)

// Placements returns the effective placements, applying the default.
//
// Nil receiver: accepted, returns nil — so a caller can ask an absent
// [ViewSection.Create] without a nil check.
func (c *SectionCreate) Placements() []string {
	if c == nil {
		return nil
	}
	if len(c.In) == 0 {
		return []string{SectionCreateInSection}
	}
	return c.In
}

// EffectiveFlow returns the flow, applying the [SectionCreateFlowModal] default.
//
// Nil receiver: accepted, returns "".
func (c *SectionCreate) EffectiveFlow() string {
	if c == nil {
		return ""
	}
	if c.Flow == "" {
		return SectionCreateFlowModal
	}
	return c.Flow
}

// PlacedIn reports whether the affordance appears at the given placement.
//
// Nil receiver: accepted, returns false — an absent create block is placed
// nowhere.
func (c *SectionCreate) PlacedIn(placement string) bool {
	return slices.Contains(c.Placements(), placement)
}

// TemplateFor returns the preselected template variant for an entity type, or
// "" when the type has no override.
//
// Nil receiver: accepted, returns "".
func (c *SectionCreate) TemplateFor(entityType string) string {
	if c == nil {
		return ""
	}
	return c.Types[entityType].Template
}

// yamlKindName names a node kind for an operator-facing error.
//
// yaml.Kind is a bitmask constant with no String method, so the alternative is
// a bare number in the message.
func yamlKindName(k yaml.Kind) string {
	switch k {
	case yaml.DocumentNode:
		return "a document"
	case yaml.SequenceNode:
		return "a list"
	case yaml.MappingNode:
		return "a mapping"
	case yaml.ScalarNode:
		return "a scalar value"
	case yaml.AliasNode:
		return "an alias"
	default:
		return "an unknown node"
	}
}

// UnmarshalYAML rejects every scalar spelling of `create:`.
//
// Absence already means "read-only", so `create: false` would be a second
// spelling of the same thing and `create: true` a second spelling of
// `create: {}`. One spelling per meaning — the same call [DarkMode.UnmarshalYAML]
// makes when it refuses `dark: true`. Without this, a scalar decodes into a
// zero-valued struct and silently enables the affordance, which for `false`
// would be the exact opposite of what the operator wrote.
func (c *SectionCreate) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		// Report the KIND and the line, not value.Value: that is empty for a
		// sequence, so `create: [a, b]` otherwise produced `invalid create ""`
		// — an empty quoted string and nothing to locate.
		return fmt.Errorf(
			"invalid create at line %d: got %s, must be a mapping "+
				"(omit the key entirely to keep the section read-only)",
			value.Line, yamlKindName(value.Kind))
	}
	// Alias to avoid recursing into this method.
	type rawSectionCreate SectionCreate
	var raw rawSectionCreate
	if err := value.Decode(&raw); err != nil {
		return fmt.Errorf("invalid create: %w", err)
	}
	*c = SectionCreate(raw)
	return nil
}

// ViewSectionField defines a field within a view section.
//
// Span places the field on the shared 12-column layout grid (see SpanColumns).
// Zero — the default, and what every auto-generated view emits — means full
// width, so a section with no spans authored reads as one scannable column.
// Adjacency is therefore always DECLARED: two fields share a row because an
// author said so, never because a viewport happened to fit them.
//
// Render is resolved server-side against the containing section — see
// ResolveFieldRender — so consumers receive an already-resolved value and
// never reimplement the inheritance rule.
//
// Widget overrides which registered widget renders this property, instead of
// the type-derived default (TKT-3R7RF3). Empty means "use the default", which
// is the SPA's defaultWidgetFor dispatch — NOT a value this package resolves.
//
// Deliberately field-level only, with no section-level counterpart, which is
// the one structural difference from Render. Render can inherit because BOTH
// of its values are valid for every field; a section-level widget would be a
// config-load error on every field whose type does not match it, turning one
// authored line into N errors the operator must override back field by field.
// Validating one would also need each field's property type — exactly the
// metamodel-dependent context RR-4ICH8M moved the field-level check out of.
//
// Relation shows the entry's edges of that relation as a field instead of a
// property: the titles of the entities at the other end, changed in place with
// a picker. It replaces Property (exactly one of the two is set) and is only
// valid in a `source: entry` / `display: properties` section, where the entry
// type is known and the field sits among the entry's own properties.
type ViewSectionField struct {
	Property string `yaml:"property,omitempty" json:"property,omitempty"`
	Relation string `yaml:"relation,omitempty" json:"relation,omitempty"`
	// Direction is the side of Relation the entry is on: outgoing (default)
	// shows the edges that start at the entry, incoming those that end at it
	// (TKT-ROK3IMR). It is not inferred, unlike the direction of a column.
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
	// StyleFrom names an enum property of the entities a relation field
	// shows; each one shows as a badge colored by that enum's `styles`
	// (TKT-CADCFX).
	StyleFrom string `yaml:"style_from,omitempty" json:"style_from,omitempty"`
	Label     string `yaml:"label,omitempty" json:"label,omitempty"`
	Span      Span   `yaml:"span,omitempty" json:"span,omitempty"`
	Render    string `yaml:"render,omitempty" json:"render,omitempty"`
	Widget    string `yaml:"widget,omitempty" json:"widget,omitempty"`
}

// ResolveFieldRender returns the effective render mode for a field within a
// section: the field's own Render, else the section's, else RenderDisplay.
//
// Single source of truth for the inheritance rule — both section builders
// call this so they cannot drift.
func ResolveFieldRender(sectionRender, fieldRender string) string {
	if fieldRender != "" {
		return fieldRender
	}
	if sectionRender != "" {
		return sectionRender
	}
	return RenderDisplay
}

// CommandConfig defines an executable command triggered from the UI.
// Context must be one of: entity, list, view, global.
type CommandConfig struct {
	Label       string            `yaml:"label"`
	Script      string            `yaml:"script"`
	Context     string            `yaml:"context"`
	AvailableOn *CommandScope     `yaml:"available_on,omitempty"`
	Confirm     string            `yaml:"confirm,omitempty"`
	Env         map[string]string `yaml:"env,omitempty"`

	// AutoOpen is INERT since TKT-93FUCV removed the server-side file
	// launcher. It used to make the SPA auto-POST /api/open-file when a
	// command emitted a `file` message; files are now downloaded by explicit
	// click, so nothing reads it.
	//
	// Parsed, but no longer served: it was dropped from the API response
	// (v1.Command) so the wire stops advertising a capability the server does
	// not have. Kept here only so an unmigrated project still loads; the
	// `command-auto-open` migration strips it.
	AutoOpen *bool `yaml:"auto_open,omitempty"`

	// Permission names the global ACL permission a principal must hold to
	// execute this command (e.g. "command:nightly-export"), granted via a
	// role's `permissions:` list in acl.yaml. It follows the
	// [acl.PermHistoryRead] pattern: commands have no entity Subject, so
	// they cannot be authorized through acl.ACL.AuthorizeWrite.
	//
	// The key is only consulted when an acl.yaml is configured. Per
	// DEC-EIHQSU authorization is bimodal: with no policy every command
	// runs (unchanged pre-ACL behavior); with a policy a command is denied
	// unless its Permission is set and held. Under `--read-only` every
	// command is denied regardless.
	//
	// NOT honored for `context: view` — view commands are denied outright
	// under any configured policy because their payload is the whole view
	// traversal closure rather than one entity (TKT-MJ02AO). Setting it on
	// a view command is a config warning.
	Permission string `yaml:"permission,omitempty"`
}

// CommandScope controls where a command button appears in the UI.
type CommandScope struct {
	Views       []string `yaml:"views,omitempty"`
	Lists       []string `yaml:"lists,omitempty"`
	EntityTypes []string `yaml:"entity_types,omitempty"`
	// Dashboard shows the command on a dashboard: `true` for the default
	// dashboard, a name for one under `dashboards:`.
	Dashboard DashboardRef `yaml:"dashboard,omitempty"`
}

// DocumentConfig defines how to render a document, either from an entry
// entity or standalone.
//
// Exactly one of Command or Script must be set. Command shells out to an
// external process that produces markdown on stdout; Script executes a Lua
// script from scripts/ under the project root and captures its stdout.
// Validated via validateDocuments at config-load time.
//
// A document is one of two KINDS, discriminated by EntityType:
//
//   - Entity-anchored (EntityType set) — renders about one entity, served at
//     /_documents/{name}/{entryID}, ACL-gated on that entity.
//   - Standalone (EntityType empty) — renders company-wide content aggregated
//     across the graph, served at /_documents/{name}, reachable from a
//     `document:` navigation entry. rela.document.entry_id is nil.
//
// The two are mutually exclusive at every consumer: each endpoint shape
// rejects the other kind rather than inventing a missing entry id.
type DocumentConfig struct {
	// Title is the display title for the document.
	Title string `yaml:"title,omitempty" json:"title,omitempty"`
	// EntityType specifies which entity types this document applies to.
	// Used by the frontend to filter which documents to show for a given entity,
	// and by the HTTP handler to reject cross-type requests (a doc with
	// entity_type=release cannot render against a ticket entity).
	//
	// EMPTY means the document is standalone (see the type doc). It is not a
	// missing-required-field: standalone is a first-class kind.
	EntityType string `yaml:"entity_type,omitempty" json:"entity_type,omitempty"`
	// Permission optionally gates rendering on a global named permission from
	// acl.yaml (the acl.PermHistoryRead / delegate-X family). Empty means any
	// principal may render the document.
	//
	// WHAT THIS GUARDS DEPENDS ON AllowACLBypass (TKT-Y3JVFK) — the two
	// meanings are different in kind, so be clear which one applies:
	//
	// Without elevation (the common case) it is an INTENT and UX gate, NOT a
	// confidentiality boundary. The document's Lua reads already go through
	// the ACL-gated lua.ReadDeps.VisibleReader, so a principal who may not
	// read the underlying entities renders a partial document either way and
	// nothing leaks. What Permission buys is that a report claiming a scope
	// its reader cannot actually compute — "company-wide revenue" rendered
	// over one manager's clients — is withheld rather than served as a
	// smaller number that looks authoritative. That is misinformation, not
	// disclosure. It also keeps unusable entries out of a sidebar. Because it
	// is not the boundary, it is optional here.
	//
	// WITH elevation it IS the confidentiality boundary, and is REQUIRED
	// (enforced in validateDocuments). An elevated render reads through a raw
	// handle, so nothing downstream bounds its output; the permission is the
	// only thing between a principal and everything the script reads. Note
	// this grants "may read whatever this script reads", not "may view this
	// report" — see the AllowACLBypass godoc.
	//
	// Honored for both document kinds. On an entity-anchored document it
	// applies IN ADDITION to the per-entity read gate (both must pass); it can
	// never widen entity visibility.
	Permission string `yaml:"permission,omitempty" json:"permission,omitempty"`
	// AllowACLBypass, when set, unlocks rela.bypass_acl inside this document's
	// Lua script, letting it read entities the requesting principal cannot see
	// (TKT-Y3JVFK). The motivating case is a report that must compute over
	// hidden rows — benchmarking a sales manager against peers whose clients
	// are invisible to them — which no acl.yaml role can express, because
	// granting enough to compute the benchmark grants enough to enumerate the
	// competitors.
	//
	// ONLY metamodel.ACLBypassRead is accepted. `write` and `read+write` are a
	// config error, because a render is served on a GET and elevated writes
	// there would be neither idempotent (browsers prefetch, users refresh, the
	// SPA retries) nor compatible with caching a principal-independent render
	// (TKT-OGR566, RR-P4E9GL). Writes a report seems to want — memoizing an
	// expensive aggregate, logging that a report was viewed — belong in an
	// automation action or a schedule, which are event-triggered, idempotent by
	// design, and already audited as writes.
	//
	// This rule REFUSES TO WIDEN an existing gap rather than closing one: a
	// document script today still has the ordinary gated rela.* write bindings
	// (TKT-PX5YL7), so a render can already mutate within the caller's own
	// permissions. What this refusal prevents is a render mutating BEYOND
	// them.
	//
	// Setting this REQUIRES Permission (see above): an elevated document with
	// no permission publishes whatever the script reads to every principal.
	//
	// The script is TRUSTED CODE. bypass_acl hands it a raw reader and nothing
	// stops it printing what it reads, so review the bypass block before
	// deploying — that review IS the mitigation, and it is why this value is
	// declared in config where a reviewer will see it.
	AllowACLBypass metamodel.ACLBypass `yaml:"allow_acl_bypass,omitempty" json:"allow_acl_bypass,omitempty"`

	// Capabilities declares which ambient capabilities this document's render
	// script may reach — http, ai, write_file, named secrets (TKT-YH52OM).
	// Omitting it grants none.
	//
	// A render is a READ surface, so the default matters more here than
	// anywhere: before this existed a document script — which cannot mutate
	// the graph beyond the caller's permissions — could still read every
	// secret and POST it outbound. Most reports need nothing; a report that
	// genuinely calls an upstream API names exactly what it needs.
	//
	// Not serialized to JSON: the SPA renders the output, not the grant.
	Capabilities metamodel.Capabilities `yaml:"capabilities,omitempty" json:"-"`
	// Command is the external render command as an ARGUMENT ARRAY, e.g.
	//   command: ["my-renderer", "{in}"]
	// It is executed directly — there is no shell, so pipes, redirection, and
	// variable expansion are not available and no quoting is required.
	//
	// The single placeholder is {in}: a temp file holding the entry entity's
	// markdown, frontmatter included. The id is the `id:` key of that
	// frontmatter, so a renderer that needs it reads it from the file.
	//
	// The former {id} / {id_lower} placeholders are GONE (TKT-QGHNVA). They
	// spliced a request-derived value into a shell string, which made the
	// entity id the one piece of user-controlled data reaching `sh -c`; an id
	// leading with "-" then landed as an option flag rather than an operand.
	// A config still using them is rejected at load time with a message naming
	// {in}, rather than silently substituting nothing.
	//
	// Mutually exclusive with Script.
	Command []string `yaml:"command,omitempty" json:"command,omitempty"`
	// Script is a relative path to a Lua file under scripts/ (e.g.
	// "docs/release_notes.lua"). The script runs in document mode with
	// rela.mode="document", rela.document.{id,entry_id}, and captures its
	// stdout as markdown. Mutually exclusive with Command.
	Script string `yaml:"script,omitempty" json:"script,omitempty"`
	// Timeout is the render timeout in seconds. Defaults to 30. Applies
	// to both Command and Script renderers.
	Timeout int `yaml:"timeout,omitempty" json:"timeout,omitempty"`
	// Edit, when set, exposes an Edit button in the standalone document view
	// header that navigates to the named form for the document's entity.
	// Absent = no button. Validated against cfg.Forms at config-load time.
	//
	// YAML caveat: a bare `edit:` line with no subkeys deserialises to nil
	// (not &DocumentEdit{}), so the no-button case includes both "field
	// omitted" and "field present but empty". Authors who want validation
	// to flag a stub block must write `edit: {}` explicitly.
	Edit *DocumentEdit `yaml:"edit,omitempty" json:"edit,omitempty"`
	// Suggestions switches next-action suggestions on or off for this view,
	// overriding next_action_surfaces. Nil: accepted, means inherit. See
	// [Config.NextActionsEnabled].
	Suggestions *bool `yaml:"suggestions,omitempty" json:"suggestions,omitempty"`
}

// IsStandalone reports whether the document renders without an entry entity.
// It is the single discriminator between the two document kinds; consumers
// must branch on this rather than testing EntityType inline, so the meaning of
// "empty entity_type" stays in one place.
func (d DocumentConfig) IsStandalone() bool {
	return d.EntityType == ""
}

// DocumentEdit configures the Edit button on the full-page document view.
// Both fields are required when the parent block is present.
type DocumentEdit struct {
	// Form is the form ID to navigate to. Must reference an existing form.
	Form string `yaml:"form" json:"form"`
	// Label is the visible button text. Author-controlled to disambiguate
	// multi-entity docs (e.g. "Edit release", "Open ticket").
	Label string `yaml:"label" json:"label"`
}

// Feed is a declarative calendar feed: a named calendar composed of one or more
// [FeedSource] projections that merge into a single calendar. It is served as
// iCalendar (.ics) and JSON at /api/v1/_feeds/<name>.{ics,json}. See
// TKT-RDM9M5 and the calfeed package.
type Feed struct {
	// Meta is optional calendar-level metadata (name, color, description).
	Meta FeedMeta `yaml:"meta,omitempty" json:"meta,omitzero"`
	// Sources are the event projections; at least one is required. Their events
	// are merged into one calendar (which is also how OR is expressed, since a
	// single source's filter clauses are ANDed).
	Sources []FeedSource `yaml:"sources" json:"sources"`
}

// FeedMeta is calendar-level metadata for a [Feed].
type FeedMeta struct {
	// Name is the calendar's display name (iCalendar X-WR-CALNAME). Defaults to
	// the feed's config key when empty.
	Name string `yaml:"name,omitempty" json:"name,omitempty"`
	// Color is an optional calendar color, e.g. "#C2185B".
	Color string `yaml:"color,omitempty" json:"color,omitempty"`
	// Description is optional calendar-level text.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
}

// FeedSource projects entities of one type into calendar events. Each surviving
// entity yields one all-day event (Phase 1). Properties are mapped to event
// fields by name; nothing is computed.
type FeedSource struct {
	// EntityType is the entity type to project. Required; validated at load.
	EntityType string `yaml:"entity_type" json:"entity_type"`
	// Where is a list of filter clauses (e.g. "status != done", "due != "),
	// all ANDed. Uses the internal/filter language. Empty selects all entities
	// of the type. There is no OR — use a second source for OR.
	Where []string `yaml:"where,omitempty" json:"where,omitempty"`
	// Date names a date-typed property mapped to the event's day
	// (DTSTART;VALUE=DATE). Required in Phase 1; entities lacking a value are
	// skipped.
	Date string `yaml:"date" json:"date"`
	// EndDate optionally names a date-typed property mapped to the (exclusive)
	// end of an all-day range (DTEND;VALUE=DATE). Omit for single-day events.
	EndDate string `yaml:"end_date,omitempty" json:"end_date,omitempty"`
	// Rrule optionally makes events recurring. Its value is disambiguated by
	// SYNTAX: a value containing "=" is a literal RFC 5545 rule applied to every
	// event ("FREQ=DAILY"); a bare identifier is a property name whose value is
	// used per entity. An unbounded rule keeps an event visible until it leaves
	// the feed. Validated at load.
	Rrule string `yaml:"rrule,omitempty" json:"rrule,omitempty"`
	// Summary names a property mapped to the event title (SUMMARY). Optional;
	// defaults to the entity type's display property when omitted.
	Summary string `yaml:"summary,omitempty" json:"summary,omitempty"`
	// Description names an optional property mapped to DESCRIPTION.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Alarm is an optional static RFC 5545 duration (e.g. "-PT9H") mapped to a
	// VALARM reminder on every event from this source.
	Alarm string `yaml:"alarm,omitempty" json:"alarm,omitempty"`
}

// CalDAVConfig groups the CalDAV collections by how they come into existence.
//
//	caldav:
//	  static:
//	    tasks: {entity_type: task, ...}
//
// Only `static:` exists today — one YAML key, one collection, at
// /calendars/<key>/. The nesting is here because a second kind is coming
// (TKT-JPDXMO): collections GENERATED from the graph, one per entity of some
// driver type, where a key names a PATTERN that expands rather than a
// collection that exists.
//
// # Why the level of nesting exists before its second member does
//
// Because adding it later is a breaking config change and adding it now is
// free. `caldav:` has never shipped in a release, so there is exactly one
// moment where the shape can be fixed without a migration and a deprecation
// cycle, and this is it.
//
// The alternative considered was a top-level sibling (`caldav:` +
// `caldav_dynamic:`). Rejected because it leaves the COMMON case unnamed: a
// reader meeting a bare `caldav:` cannot tell there is another kind until they
// happen to see the sibling, and the sibling is the rarer feature. Naming both
// halves makes the pairing self-describing at the point of confusion.
//
// `dynamic:` is deliberately NOT declared yet. A config key that parses and
// then errors with "not implemented" is worse than one that does not parse —
// the second tells the operator the truth immediately. It slots in as a pure
// addition when the feature lands.
type CalDAVConfig struct {
	// Static declares collections one-to-one with config keys: the key is the
	// URL segment and the alias key (so it must stay stable — users paste the
	// URL into clients), and Meta.Name is the display label.
	Static map[string]CalDAVCollection `yaml:"static,omitempty" json:"static,omitempty"`
	// Dynamic declares PATTERNS that expand: each key yields one collection per
	// entity of its driver type, so `project_tasks` over 40 projects serves 40
	// collections named `project_tasks--PROJ-1` … See [CalDAVDynamicCollection].
	Dynamic map[string]CalDAVDynamicCollection `yaml:"dynamic,omitempty" json:"dynamic,omitempty"`
}

// IsZero reports whether any CalDAV collection is configured, so `omitzero`
// keeps an unconfigured server's JSON free of an empty caldav object.
func (c CalDAVConfig) IsZero() bool { return len(c.Static) == 0 && len(c.Dynamic) == 0 }

// CalDAVUnlinkPolicy decides what a DELETE against a dynamic collection does
// when it removes an entity's LAST membership.
//
// A DELETE addressed at `project_tasks--PRJ-home/TSK-1.ics` names a MEMBERSHIP,
// not the entity: the user removed the to-do from Home, not from existence. So
// the edge is always what goes. The only real question is what should happen to
// an entity that now belongs to nothing, and that is genuinely
// deployment-specific — hence a policy rather than a hardcoded answer.
//
// Removing a NON-last membership is never affected: the entity still belongs
// somewhere, so only the edge is removed whatever the policy says.
type CalDAVUnlinkPolicy string

// Unlink policies.
const (
	// CalDAVUnlinkAuto derives the answer from the relation's own cardinality,
	// and is the default.
	//
	// If the relation declares `min_outgoing >= 1`, an entity with no
	// memberships violates a constraint the OPERATOR already stated in the
	// metamodel, so the collection's `on_delete:` is applied — the schema is
	// the single source of truth for whether membership is mandatory, rather
	// than a second setting that can disagree with it.
	//
	// Otherwise the entity is kept with its edge removed: membership is
	// optional by declaration, so an entity belonging to nothing is a legal
	// state and destroying it would exceed what the user asked for.
	//
	// CAVEAT: a cardinality violation is a WARNING at write time in rela
	// (DEC-HWZHA — a write is never blocked for one), so `min_outgoing` is read
	// here as a statement of intent, not as an enforced invariant.
	CalDAVUnlinkAuto CalDAVUnlinkPolicy = "auto"
	// CalDAVUnlinkKeep always keeps the entity, removing only the edge. The
	// entity survives outside every dynamic collection, reachable through a
	// static collection or the web app.
	CalDAVUnlinkKeep CalDAVUnlinkPolicy = "keep"
	// CalDAVUnlinkDelete always applies the collection's `on_delete:` when the
	// last membership goes — for deployments where a to-do outside every
	// project is meaningless.
	CalDAVUnlinkDelete CalDAVUnlinkPolicy = "delete"
)

// OrDefault returns the policy, defaulting to [CalDAVUnlinkAuto].
func (p CalDAVUnlinkPolicy) OrDefault() CalDAVUnlinkPolicy {
	if p == "" {
		return CalDAVUnlinkAuto
	}
	return p
}

// dynamicNameSep joins a pattern key to its driver id in the URL segment
// (`project_tasks--PRJ-1`). Mirrors internal/httpapi's feedUIDSep; duplicated
// rather than imported because dataentryconfig must not depend on dataentry.
const dynamicNameSep = "--"

// CalDAVDynamicCollection declares a PATTERN that expands into one collection
// per entity of a driver type — a to-do list per project, per sprint, per
// person.
//
// The key names the pattern, not a collection: `project_tasks` is not
// addressable, `project_tasks--PROJ-1` is. That is why `dynamic:` is a named
// sibling of `static:` rather than more entries in one map — a reader can tell
// which keys are collections and which expand.
//
// # The composite URL segment is FORCED, not chosen
//
// The CalDAV library httpapi serves through classifies a resource by its
// DEPTH below the mount prefix (root / principal / home-set / calendar /
// object), so `calendars/project_tasks/PROJ-1/` would be read as an OBJECT, not
// a collection. The pattern key and the driver id must therefore share one path
// segment.
//
// `--` is the separator because entity ids cannot contain it (they match
// `^[A-Za-z0-9][A-Za-z0-9_-]*$`), so the split is unambiguous and needs no
// escaping — which matters, because a collection URL has to stay human-typable:
// Thunderbird does not auto-discover collections and the user pastes it by hand.
//
// # Why the key stays
//
// Deriving the segment from EntityType instead (`task--PROJ-1`) would drop the
// key and read more cleanly, but it collides the moment two patterns share a
// driver — tasks-per-project AND bugs-per-project both want a segment from
// `project`. A map keyed by name makes that collision impossible by
// construction; a list would only catch it in validation.
type CalDAVDynamicCollection struct {
	// CalDAVCollection carries the whole mapping — entity_type, summary, due,
	// completion, read_only, defaults, on_delete. Embedded rather than repeated
	// so a dynamic collection maps EXACTLY like a static one, and a mapping
	// feature added later applies to both without a second implementation.
	CalDAVCollection `yaml:",inline"`
	// DriverType is the entity type whose instances become collections. One
	// collection per readable entity of this type.
	DriverType string `yaml:"driver_type" json:"driver_type"`
	// Relation is the relation type linking a member to its driver entity.
	//
	// Serves BOTH directions, which is why there is no separate create block:
	// outbound it selects members ("tasks with `belongs-to` → this project"),
	// and inbound a client-created to-do gets exactly this edge. Without the
	// inbound half a new to-do would land in the entity type but in NO
	// collection, and vanish from the client on the next sync.
	Relation string `yaml:"relation" json:"relation"`
	// Direction is the member→driver edge direction, defaulting to outgoing
	// (the member points AT the driver, e.g. task --belongs-to--> project).
	Direction Direction `yaml:"direction,omitempty" json:"direction,omitempty"`
	// OnUnlink decides what a DELETE means when it removes the entity's LAST
	// membership. See [CalDAVUnlinkPolicy]; empty means [CalDAVUnlinkAuto].
	OnUnlink CalDAVUnlinkPolicy `yaml:"on_unlink,omitempty" json:"on_unlink,omitempty"`
}

// CalDAVCollection declares one CalDAV collection: a single entity type
// projected to a calendar component, and the inverse mapping applied when a
// client writes back.
//
// ONE COLLECTION = ONE ENTITY TYPE = ONE SYMMETRICAL MAPPING. Unlike [Feed],
// there is no sources list and no separate create block: the same declaration
// serves both directions, so the create-target is simply the collection's type.
// This diverges from `feeds:` deliberately, because the protocols differ. ICS is
// one URL per feed and read-only, so [Feed.Sources] is its only way to combine
// entity types into one calendar. CalDAV is one account URL enumerating N
// collections — a client discovers every collection from a single account — so
// an operator who wants tasks AND bugs declares two collections and the user
// still configures the account once.
//
// The payoff is that the mapping is bidirectional by construction: with several
// sources the read mapping would be a union while the write mapping is one
// branch of it, requiring a create block purely to re-state which branch.
//
// Trade accepted: an interleaved mixed-type list is not expressible. Two
// collections give the same visibility with separate colors and independent
// toggling, which is arguably the better default.
type CalDAVCollection struct {
	// Meta is optional collection-level metadata (display name, color).
	Meta FeedMeta `yaml:"meta,omitempty" json:"meta,omitzero"`
	// Component is the calendar component this collection carries: "vtodo"
	// (default) or "vevent". A collection advertises exactly one, because
	// Apple's clients segregate by component set — Reminders binds only to a
	// VTODO collection and Calendar.app creates its own separate VEVENT one, so
	// a mixed collection is invisible to one of them.
	Component string `yaml:"component,omitempty" json:"component,omitempty"`
	// EntityType is the entity type this collection projects, and the type an
	// inbound create constructs. Required; validated at load.
	EntityType string `yaml:"entity_type" json:"entity_type"`
	// Where is a list of filter clauses, all ANDed, in the internal/filter
	// language. Empty selects every entity of the type.
	Where []string `yaml:"where,omitempty" json:"where,omitempty"`
	// Due names the date- or datetime-typed property mapped to the entry's
	// deadline (VTODO DUE / VEVENT DTSTART). Optional: a to-do without a
	// deadline is legal and common.
	Due string `yaml:"due,omitempty" json:"due,omitempty"`
	// Summary names the property mapped to SUMMARY. Optional; defaults to the
	// entity type's display property.
	Summary string `yaml:"summary,omitempty" json:"summary,omitempty"`
	// Description names an optional property mapped to DESCRIPTION, or the
	// sentinel [CalDAVDescriptionBody] to map the entity's markdown BODY.
	//
	// The body is usually the right target. DESCRIPTION is the one free-text,
	// multi-line field a to-do has, and the body is where rela puts multi-line
	// prose — a `string` property is a single-line form field everywhere else in
	// the app, so routing a client's notes into one makes the SPA render a
	// paragraph in a text input.
	Description string `yaml:"description,omitempty" json:"description,omitempty"`
	// Priority names an optional INTEGER property mapped straight onto the RFC
	// 5545 PRIORITY value (0-9). Mutually exclusive with PriorityMap, which is
	// what a project modeling priority as an enum wants instead.
	Priority string `yaml:"priority,omitempty" json:"priority,omitempty"`
	// PriorityMap maps PRIORITY onto a non-integer property (typically an enum)
	// by BUCKETING the 0-9 range. See [CalDAVPriorityMap].
	PriorityMap *CalDAVPriorityMap `yaml:"priority_map,omitempty" json:"priority_map,omitempty"`
	// Location names an optional string property mapped to LOCATION.
	Location string `yaml:"location,omitempty" json:"location,omitempty"`
	// Categories names an optional property mapped to CATEGORIES. A list-typed
	// property maps element-wise; a string property maps to a single category.
	Categories string `yaml:"categories,omitempty" json:"categories,omitempty"`
	// Start names an optional date- or datetime-typed property mapped to
	// DTSTART — when work on a to-do begins, as against the DUE deadline.
	Start string `yaml:"start,omitempty" json:"start,omitempty"`
	// Rrule is an optional recurrence rule, in the same two forms `feeds:`
	// accepts: a literal RFC 5545 rule ("FREQ=WEEKLY") or a bare property name
	// whose per-entity value supplies one. Read-only — see the CalDAV docs.
	Rrule string `yaml:"rrule,omitempty" json:"rrule,omitempty"`
	// ReadOnly names mapped fields whose inbound value is DISCARDED: they are
	// still projected outward, but a client's edit to one never reaches the
	// entity. See [CalDAVReadOnlyFields] for the accepted names.
	//
	// This is a CONTAINMENT control, not an authorization one — the two are
	// orthogonal and compose. ACL answers "may this principal write at all",
	// per type and op, by refusing the request with a 403. ReadOnly answers
	// "may a CalDAV client own this field", per mapped field, by accepting
	// the request and dropping the field. An operator who wants clients to
	// touch nothing should withhold the ACL grant, not populate this list.
	//
	// What it contains is a foreign data model. A CalDAV client is software
	// the operator does not control: it decides what to send and reconstructs
	// the whole VTODO on every edit, so a field it maps badly is rewritten
	// even when the user touched something else. Observed on the wire: Apple
	// Reminders normalizes DTSTART to match DUE on an all-day to-do, and
	// Thunderbird's rich-text notes arrive flattened.
	//
	// A discarded field is not a failed write: the fields that ARE writable
	// apply, and the response carries the entity's real values. Rejecting the
	// whole PUT instead would discard the completion tick the user actually
	// meant, since clients send every field on every edit.
	//
	// Whether the CLIENT then shows the revert is its own choice and they
	// differ — Reminders reverts within seconds, Thunderbird has been seen
	// keeping an optimistic copy across a restart. The guarantee here is that
	// the value never reaches rela, not that the app looks right.
	ReadOnly []string `yaml:"read_only,omitempty" json:"read_only,omitempty"`
	// Completion maps the completion state in both directions. Required for a
	// vtodo collection: without it a client could not check anything off.
	Completion *CalDAVCompletion `yaml:"completion,omitempty" json:"completion,omitempty"`
	// Defaults are literal property values applied when a CLIENT creates an
	// entry. A client-created to-do carries only a summary (verified against
	// Apple Reminders), so this is how a required property that VTODO cannot
	// supply gets a value.
	Defaults map[string]string `yaml:"defaults,omitempty" json:"defaults,omitempty"`
	// OnDelete is the property mutation applied when a client DELETEs an entry.
	// Absent means deletion is refused (403) — see the type doc.
	OnDelete *CalDAVOnDelete `yaml:"on_delete,omitempty" json:"on_delete,omitempty"`
}

// CalDAVCompletion maps a VTODO's completion state to entity properties.
//
// STATUS, COMPLETED and PERCENT-COMPLETE are treated as ONE logical event, not
// three independent property mappings: Apple writes all three together, and RFC
// 4791 §7.8.9's canonical "pending to-dos" filter keys on COMPLETED while a UI
// reads STATUS — so a half-set state reads as done in one client and pending in
// another.
type CalDAVCompletion struct {
	// StatusProperty names the entity property holding completion state.
	// Required.
	StatusProperty string `yaml:"status_property" json:"status_property"`
	// CompletedValue is the StatusProperty value meaning "done". Required, and
	// validated against the property's enum when it has one.
	CompletedValue string `yaml:"completed_value" json:"completed_value"`
	// PendingValue is the value an inbound un-completion restores. Required.
	PendingValue string `yaml:"pending_value" json:"pending_value"`
	// CompletedAt optionally names a datetime property that receives the
	// COMPLETED timestamp. Omit to discard it.
	CompletedAt string `yaml:"completed_at,omitempty" json:"completed_at,omitempty"`
}

// CalDAVPriorityMap maps the RFC 5545 PRIORITY integer onto a property whose
// values are not integers — typically an enum like low/normal/high.
//
// # Why buckets rather than exact values
//
// PRIORITY is an integer 0-9 (RFC 5545 3.8.1.9: 1-4 high, 5 normal, 6-9 low,
// 0 undefined), but clients expose three or four labels and pick their own
// number inside each band. Verified on the wire: Thunderbird sends 1 for its
// "Hoog" and Apple Reminders sends 9 for its "Laag". An exact-value table would
// therefore have to enumerate every integer a client might choose, and would
// silently drop the ones it missed.
//
// So each entry claims a RANGE. Inbound, the first bucket containing the
// received value wins. Outbound, the bucket's Value is emitted — the number a
// client will map back to the same label.
type CalDAVPriorityMap struct {
	// Property names the entity property holding the priority. Required.
	Property string `yaml:"property" json:"property"`
	// Buckets map ranges of the 0-9 PRIORITY space onto property values.
	// Required and non-empty; validated for range sanity and enum membership.
	Buckets []CalDAVPriorityBucket `yaml:"buckets" json:"buckets"`
}

// CalDAVPriorityBucket is one band of the PRIORITY range.
type CalDAVPriorityBucket struct {
	// Value is the property value this band means, e.g. "high".
	Value string `yaml:"value" json:"value"`
	// From and To bound the band inclusively, within 0-9. A single-number band
	// sets both to the same value.
	From int `yaml:"from" json:"from"`
	To   int `yaml:"to" json:"to"`
	// Emit is the number rendered outbound for this value. Defaults to From,
	// which is the strongest number in the band — a client shown "high" should
	// see the value most likely to round-trip as high elsewhere.
	Emit int `yaml:"emit,omitempty" json:"emit,omitempty"`
}

// EmitValue is the PRIORITY integer to render for this bucket.
func (b CalDAVPriorityBucket) EmitValue() int {
	if b.Emit != 0 {
		return b.Emit
	}
	return b.From
}

// CalDAVOnDelete is the mutation applied when a client deletes an entry.
//
// A CalDAV DELETE maps to a property change rather than an entity delete,
// because the client gesture is a swipe: rela has no soft-delete, and
// DeleteEntity cascades to relations, so a mis-swipe would destroy a graph node
// and its edges. Set Hard to opt into a real delete.
type CalDAVOnDelete struct {
	// Set is the property mutation to apply, e.g. {status: cancelled}.
	Set map[string]string `yaml:"set,omitempty" json:"set,omitempty"`
	// Hard opts into a real entity delete instead of a property mutation.
	// Mutually exclusive with Set.
	Hard bool `yaml:"hard,omitempty" json:"hard,omitempty"`
}

// CalDAV component kinds, as spelled in `component:`.
const (
	CalDAVComponentTodo  = "vtodo"
	CalDAVComponentEvent = "vevent"
)

// CalDAVDescriptionBody is the sentinel `description:` value that maps
// DESCRIPTION to the entity's markdown BODY rather than to a property.
//
// A reserved word rather than a separate `description_body: true` key, so the
// mapping stays one line with one meaning. The cost is that a property genuinely
// named "body" is not addressable this way; the config validation says so out
// loud rather than silently preferring one reading.
const CalDAVDescriptionBody = "body"

// The field names accepted in `read_only:`. These are the MAPPING's names —
// the YAML keys of [CalDAVCollection] — not entity property names and not
// iCalendar property names.
//
// Naming the mapping is what makes the rule survive a config edit: an operator
// who repoints `due: deadline` at another property does not have to remember to
// update a read-only list that named `deadline`. It also means one name covers
// both spellings of a mapping — `priority` covers `priority_map` too, and
// `description` covers the body sentinel — because from the client's side those
// are one field either way.
const (
	CalDAVFieldSummary     = "summary"
	CalDAVFieldDescription = "description"
	CalDAVFieldDue         = "due"
	CalDAVFieldPriority    = "priority"
	CalDAVFieldLocation    = "location"
	CalDAVFieldCategories  = "categories"
	CalDAVFieldStart       = "start"
	CalDAVFieldCompletion  = "completion"
)

// CalDAVReadOnlyFields lists every name `read_only:` accepts, in the order the
// config validation reports them.
//
// `rrule` is absent deliberately: it is already read-only in every
// configuration, so listing it would imply the others are writable by contrast
// and that naming it changes something. `uid` and `url` are likewise absent —
// neither is a mapped field.
var CalDAVReadOnlyFields = []string{
	CalDAVFieldSummary,
	CalDAVFieldDescription,
	CalDAVFieldDue,
	CalDAVFieldPriority,
	CalDAVFieldLocation,
	CalDAVFieldCategories,
	CalDAVFieldStart,
	CalDAVFieldCompletion,
}

// IsReadOnly reports whether inbound writes to a mapped field are discarded.
//
// Case-insensitive, matching how the rest of the config treats operator-typed
// identifiers, so `read_only: [Summary]` behaves as written rather than
// silently doing nothing.
func (c CalDAVCollection) IsReadOnly(field string) bool {
	for _, f := range c.ReadOnly {
		if strings.EqualFold(strings.TrimSpace(f), field) {
			return true
		}
	}
	return false
}

// ComponentOrDefault returns the collection's component, defaulting to vtodo.
// VTODO is the default because a VEVENT projection is already served read-only
// by `feeds:`; a CalDAV collection exists primarily to make to-dos writable.
func (c CalDAVCollection) ComponentOrDefault() string {
	if c.Component == "" {
		return CalDAVComponentTodo
	}
	return c.Component
}

// NavPlacement says where a navigation entry's view appears and how much it
// weighs: a flyout instead of a page, a phone tab instead of a menu row.
type NavPlacement struct {
	// Open says where the entry's view appears: "page" (the default, also
	// the empty value) navigates to it, and "flyout" slides it out of the
	// sidebar over the current page for a quick look, without navigating.
	// The flyout closes on the next navigation.
	//
	// Lists and named dashboards support flyouts.
	Open string `yaml:"open,omitempty" json:"open,omitempty"`

	// Weight "main" says the user needs this destination in reach at all
	// times: a phone shows it as a tab. Empty is an ordinary entry. Only a
	// destination or pile entry that opens as a page can carry it, and a
	// navigation tree has at most [NavMainMax] main entries, each with its own
	// destination. Enforced by validateNavWeight and validateNavMains.
	Weight string `yaml:"weight,omitempty" json:"weight,omitempty"`
}

// AppPages are the navigation entry kinds that link to one of rela's own
// pages rather than to a configured view.
type AppPages struct {
	Search   bool `yaml:"search,omitempty" json:"search,omitempty"`
	Settings bool `yaml:"settings,omitempty" json:"settings,omitempty"`
	// Analysis links the entry to the Analysis page.
	Analysis bool `yaml:"analysis,omitempty" json:"analysis,omitempty"`
}
