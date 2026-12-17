import type { NavItemStatus } from 'rela-components/types'
import type {
  ChannelMessageCards,
  ChannelMessageDisplay,
} from 'rela-components/components/channel/types'
import type { SortSpec } from './schema'
import type { ScriptError } from './scriptError'

interface ResolvedPalette {
  light: Record<string, string>
  dark?: Record<string, string>
  darkDisabled?: boolean
}

export interface QuickEntryConfig {
  form: string
  list?: string
  shortcut?: string
}

export interface Config {
  app: AppConfig
  /** Deployment description for the global "About" help (TKT-DUQBD0). */
  about_description?: string
  styles?: Record<string, Record<string, string>>
  palette?: ResolvedPalette
  forms: Record<string, FormConfig>
  /**
   * How the channel composer and messages present the message types of
   * realtime.yaml, keyed by channel type (TKT-91BK6F). Absent without a
   * `channels:` section.
   */
  channels?: Record<string, ChannelPresentation>
  lists: Record<string, ListConfig>
  views: Record<string, ViewConfig>
  /**
   * Per-entity-TYPE UX bindings, keyed by entity type — unlike `views`, which
   * is keyed by view id. Optional: the Go side omits the key when no entry is
   * configured.
   */
  entity_views?: Record<string, EntityViewConfig>
  kanbans: Record<string, KanbanConfig>
  /** Optional: the Go side omits the key entirely when no calendar is configured. */
  calendars?: Record<string, CalendarConfig>
  gantts?: Record<string, GanttConfig>
  sankeys?: Record<string, SankeyConfig>
  grids?: Record<string, GridConfig>
  dashboard?: DashboardConfig
  /** Named dashboards (TKT-5LQNLY), reached at `/dashboard/<name>`. */
  dashboards?: Record<string, DashboardConfig>
  /**
   * The `header_buttons:` toggles as configured (TKT-31822PN). Never evaluated
   * here; `/_sidebar` serves the per-principal answer as `header_buttons`.
   */
  header_buttons?: { history?: ChromeToggle; add_to_pile?: ChromeToggle }
  /** The `list_buttons:` toggles as configured; resolved on `/_sidebar`. */
  list_buttons?: { add_to_pile?: ChromeToggle }
  actions?: Record<string, ActionConfig>
  navigation: NavigationEntry[]
  /** Tabbed screens keyed by page id (TKT-ITQ0HL). Absent without `pages:`. */
  pages?: Record<string, PageConfig>
  documents?: Record<string, DocumentConfig>
  apps?: Record<string, AppEntry>
  /**
   * Operator-declared priority tiers for next-action suggestions, so the UI
   * can label a band rather than echo a raw id. The SOURCES are deliberately
   * absent: a suggestion arrives fully resolved from /_next_action, and
   * serving the rules would invite a client-side re-implementation of the
   * engine (same reasoning as "no useACL() composable").
   */
  next_action_bands?: NextActionBand[]
  /**
   * Whether piles are offered to this principal (TKT-K3RJLH): the service is
   * wired and the principal has an owner identity. Absent from a server
   * without piles, which hides every piles affordance.
   */
  piles_available?: boolean
  /** The `piles:` block of app.yaml; null or absent when not declared. */
  piles?: PilesConfig | null
}

/** Which audit views the sidebar offers (TKT-X1ZFO04). */
export interface SidebarAudit {
  /** A database audit log is wired, so an entity page shows its Changes panel. */
  changes: boolean
  /** The log is wired and this principal holds audit:read. */
  global: boolean
}

/** The `piles:` block: what the pile panel offers beyond its own controls. */
export interface PilesConfig {
  /** Global action ids, run once per item. */
  actions: string[]
  /** Transform names; empty offers every registered transform. */
  export: string[]
  /** Entity-page buttons that put the entity on a declared pile or take it off. */
  toggles?: PileToggle[]
}

/** One `piles.toggles` entry. */
interface PileToggle {
  /** The declared pile's key. */
  pile: string
  /** Shown while the entity is off the pile; defaults to the pile's icon. */
  icon?: string
  /** Shown while the entity is on the pile; defaults to `icon`. */
  icon_active?: string
  /** Defaults to the pile's name. */
  label?: string
  /** The types the button shows on; empty or absent shows it on all. */
  entity_types?: string[]
}

/** A custom app surfaced in the SPA (HTML fetched from /api/v1/_apps/{id}). */
export interface AppEntry {
  title?: string
  label?: string
  description?: string
}

export interface ActionConfig {
  label?: string
  key?: string
  /**
   * `true` asks before running; a string asks with that text (TKT-VVS16W).
   * Where an action appears on a DETAIL page is decided by the server and
   * published as `_actions['action:<id>']` on the entity; the scope, `when`
   * and `permission` that decide it are deliberately not served here.
   */
  confirm?: boolean | string
  set?: Record<string, string>
  /** A list whose `assign:` this action applies to the selected rows. */
  assign?: string
  script?: string
  description?: string
  params?: Record<string, string>
  /**
   * Present on an `llm:` action that runs on several entities in one request
   * (TKT-I2SRNWR). Only `batch` is served; the prompt and outputs are not.
   */
  llm?: { batch?: { max: number } }
  /**
   * How an entity page draws the action: `danger` for a destructive button.
   * Absent is the normal button. The action's confirm dialog takes the same
   * style wherever the action runs; other surfaces draw their buttons as
   * before.
   */
  style?: 'danger'
  /**
   * Position among the entity page's actions: lower first, then by label.
   * Absent counts as 0.
   */
  order?: number
}

export interface AppConfig {
  /** The app.yaml `ui.deck.quick_entry:` block (TKT-24L1H36), served under `app`. */
  quick_entry?: QuickEntryConfig
  name: string
  description?: string
  /**
   * Base URL of the configured PlantUML rendering server, or absent/empty
   * when PlantUML rendering is disabled. A non-empty value is the on switch
   * for ```plantuml diagram rendering (see renderPlantUMLDiagrams). The key
   * is snake_case to match the server's JSON tag verbatim — there is no
   * client-side casing transform.
   */
  plantuml_server_url?: string
  /**
   * The project's default interface language (`app.language`), a BCP 47
   * tag, or absent to follow the browser. A user's own choice wins over it.
   */
  language?: string
  /**
   * The interface languages a user may pick (`app.languages`), base
   * languages such as `en`. Absent means every language the app has.
   */
  languages?: string[]
  // The world a request lands in when the URL names none. '' / absent means
  // the raw default faces. Presentation only — the read grant is re-checked
  // per request, so this changes which face a bare URL resolves to, not who
  // may see it.
  default_world?: string
  // Where the world switcher renders (`app.world_switcher`): `header` in the
  // sidebar header, `none` nowhere. The server resolves an unset key to
  // `header`; absent only on an older server, which always rendered it.
  world_switcher?: 'header' | 'none'
  // Whether THIS DEPLOYMENT can serve version history. Content versioning is
  // a postgres-only optional store capability; on fs/mem the `/_history`
  // endpoint answers a named 501.
  //
  // Consumers render the History affordance ABSENT when false — not disabled.
  // A greyed-out button still advertises a feature the deployment does not
  // have, and an ungated one can only fail.
  //
  // Absent (a server too old to send it) is treated as FALSE by the store,
  // unlike `worldReadable`'s unknown-is-permitted default. The directions
  // differ because the mistakes differ: hiding a working History button is a
  // missing feature someone reports, while showing a broken one on every fs
  // deployment is the affordance-that-lies shape this flag exists to remove.
  history_enabled?: boolean
  // Real-time co-editing of entity bodies (TKT-CJL604). Absent means off.
  collab_enabled?: boolean
  /** Names the relay process's rooms; the SPA joins with it (TKT-CJL604). */
  collab_epoch?: string
  /**
   * `ui.deck.about:`: the version and links the About dialog shows below the
   * description. Absent when neither is configured.
   */
  about?: { version?: string; links?: { label: string; url: string }[] }
}

export interface FormConfig {
  entity: string
  title?: string
  description?: string
  mode?: 'edit' | string
  body?: boolean
  /**
   * Wizard layout. Mutually exclusive with fields/relations (the server
   * rejects both). When present the form renders one step at a time with
   * next/back navigation instead of a single page.
   */
  steps?: FormStep[]
  fields?: FormField[]
  relations?: FormRelation[]
}

export interface FormStep {
  title: string
  /** Markdown shown below the step heading. */
  description?: string
  /** Longer markdown help, collapsed behind a "More information" toggle. */
  details?: string
  /** Condition expression; the step is hidden/skipped when it evaluates false. */
  visible_when?: string
  fields?: FormFieldOrRelation[]
  relations?: FormFieldOrRelation[]
}

/**
 * What happens to a field's STORED value when its `visible_when` turns false
 * (BUG-FB0LN8). Hiding is presentation; the default does not touch data.
 *
 * - `no` (default) — keep the value; hide/reveal is lossless.
 * - `yes`          — clear it when the branch hides.
 *
 * `confirm` asks before clearing and undoes the TRIGGERING change on decline —
 * it is not merely `yes` with a prompt. It requires the propose/commit seam
 * (TKT-7S5735): the decision happens before anything is applied, so a decline
 * is a true no-op rather than a rollback.
 */
export type ClearWhenHidden = 'no' | 'yes' | 'confirm'

interface FormField {
  property?: string
  widget?: string
  label?: string
  placeholder?: string
  /** Markdown shown below the field. */
  help?: string
  /** Markdown behind an info button next to the label. */
  hint?: string
  default?: unknown
  readonly?: boolean
  hidden?: boolean
  /** Condition expression; the field is hidden when it evaluates false. */
  visible_when?: string
  /** Condition expression; the field is required only when it evaluates true. */
  required_when?: string
  /** Fate of the stored value when `visible_when` turns false. Default `no`. */
  clear_when_hidden?: ClearWhenHidden
  /**
   * Carry this field's value across a "Create & add another" reset
   * (TKT-7YHKD1) instead of clearing it. The reset is clean by default.
   */
  keep_on_add_another?: boolean
  /**
   * Width on the 12-column form grid (TKT-5V8704). Absent means full width —
   * one field per row, the default. Same semantics as a view section field's
   * span, so an author learns the model once.
   */
  span?: number
}

/**
 * A channel message field: the [FormField] keys a composer has behaviour
 * for. The server refuses every other key at load.
 */
type ChannelField = Pick<
  FormField,
  'property' | 'label' | 'placeholder' | 'help' | 'widget' | 'span' | 'hidden'
>

/** One `channels.<channel type>` entry of app.yaml. */
export interface ChannelPresentation {
  /**
   * Keyed by message type. `display: cards` shows an object list as cards,
   * as `cards` says; the server refuses the one without the other.
   */
  messages?: Record<
    string,
    {
      fields?: ChannelField[]
      display?: ChannelMessageDisplay | 'cards'
      cards?: ChannelMessageCards
      offer?: boolean
    }
  >
  /**
   * The session header. `display: compact` folds the list of states at
   * every width; absent, it folds only in a narrow panel.
   */
  session?: { display?: string }
  /**
   * Where the channel type sits on an entity page. `above_relations` puts it
   * before the first view section that does not show the entry; absent, it
   * sits in the channels block at the end of the page.
   */
  // A value from a newer server reads as the default.
  placement?: 'above_relations' | (string & {})
}

export interface RelationProperty {
  property: string
  label?: string
  required?: boolean
}

interface FormRelation {
  relation: string
  direction?: 'outgoing' | 'incoming'
  target_type?: string
  label?: string
  /** Markdown shown below the picker. */
  help?: string
  /** Markdown behind an info button next to the label. */
  hint?: string
  required?: boolean
  widget?: string
  properties?: RelationProperty[]
  /** Condition expression; the relation widget is hidden when it evaluates false. */
  visible_when?: string
  /**
   * Carry this field's value across a "Create & add another" reset
   * (TKT-7YHKD1) instead of clearing it. The reset is clean by default.
   */
  keep_on_add_another?: boolean
}

// Unified type for form fields that can be either property fields or relation fields
export interface FormFieldOrRelation {
  // Property field props
  property?: string
  placeholder?: string
  help?: string
  hint?: string
  default?: unknown
  readonly?: boolean
  hidden?: boolean
  transitions?: Record<string, string[]>
  // Relation field props
  relation?: string
  direction?: 'outgoing' | 'incoming'
  target_type?: string
  required?: boolean
  properties?: RelationProperty[]
  // Common props
  label?: string
  widget?: string
  /**
   * Carry this entry's value across a "Create & add another" reset
   * (TKT-7YHKD1). Applies to BOTH halves of the union — the batch context an
   * operator most wants to keep (a project, an assignee) is usually a
   * relation. See FormField.
   */
  keep_on_add_another?: boolean
  /**
   * Width on the 12-column form grid; absent = full width. See FormField.
   *
   * Only meaningful on the FIELD half of this union. A relation entry renders
   * via RelationCards / RelationPicker, which do not read it — those widgets
   * (a card list, a searchable multi-select) have a natural minimum width that
   * a narrow column would break. The config validator rejects a span on a
   * relation so an author is told rather than left wondering.
   */
  span?: number
  // Wizard conditions (see FormField / FormRelation)
  visible_when?: string
  required_when?: string
  /**
   * Fate of the stored value when `visible_when` turns false. Default `no`.
   * Property fields only — a relation's hidden-branch handling is the separate
   * `pruneWizardHiddenRelations` mechanism, and steps have no such key (a step
   * hiding is just "all its fields hid", each honoring its own setting).
   */
  clear_when_hidden?: ClearWhenHidden
}

/** One assigned value: a literal, or an expression the server evaluates. */
type AssignValueConfig = { value: string } | { expr: string }

/**
 * What an item gets when it enters a list or is dropped on a page's sidebar
 * entry. The SPA never evaluates it: `/_assign` resolves and writes it.
 */
interface AssignConfig {
  entity_type?: string
  properties?: Record<string, AssignValueConfig>
  relations?: Record<string, string>
}

export interface ListConfig {
  /** Set when the list assigns values to items entering it. */
  assign?: AssignConfig
  /** Empty on a list with several types; `entities` names them. */
  entity: string
  /**
   * The types of a list with several types, abstract types expanded. Its
   * rows come from `/_lists/{id}/rows`, and every property it names has the
   * same shape on each type.
   */
  entities?: string[]
  /** Create form per type, for a list with `entities`. */
  create_forms?: Record<string, string>
  title?: string
  /** Markdown rendered above the list. `description` is a fallback alias. */
  header?: string
  /** Markdown rendered below the list. */
  footer?: string
  /** Fallback for `header`; the previously-unused field, used when `header` is unset. */
  description?: string
  /** Text an empty list shows, replacing the built "No People found.". */
  empty_message?: string
  columns: ListColumn[]
  filters?: ListFilter[]
  filter_controls?: FilterControl[]
  default_sort?: SortSpec[]
  /**
   * Entity types whose change can change a roll-up of `entity`, nested
   * roll-ups included, sorted. The server derives it; a change to any of
   * them refetches the list.
   */
  refresh_types?: string[]
  create_form?: string
  /**
   * World the create button opens its form in, when a new entity belongs in a
   * different face than this list shows (a published ISMS list creates a
   * draft). Empty means the list's own world. The button is gated on the
   * principal being able to read THIS world, not the ambient one.
   */
  create_world?: string
  /**
   * Named query scope from the entity type's `query_scopes:`, deciding which
   * rows are members. Absent means the type's `default` scope applies; `all`
   * withdraws it.
   *
   * Sent as `?query_scope=` because the list endpoint is keyed by entity TYPE
   * — the server cannot tell which configured list is on screen, so the client
   * has to say. Never send an empty string: a name that does not resolve is a
   * 400, and "" resolves to nothing.
   */
  query_scope?: string
  edit_form?: string
  page_size?: number
  actions?: string[]
  /**
   * Actions offered as header buttons that run without a selected row. A
   * button shows only when the list response's `_actions` carries
   * `action:<id>: true`; the permission behind it is not served here.
   */
  toolbar_actions?: string[]
  /** Splits the list into sections. Absent means a flat, paged list. */
  group_by?: ListGroupBy
  /**
   * `manual` lets each user drag the rows into their own order
   * (TKT-AVNEX5T). Absent means the list sort.
   */
  order?: typeof LIST_ORDER_MANUAL
}

/** The list `order:` value that turns on the per-user manual order. */
export const LIST_ORDER_MANUAL = 'manual'

/** The relative date buckets, in the order their sections appear. */
export type DateBucket =
  'overdue' | 'today' | 'tomorrow' | 'next_7_days' | 'this_week' | 'next_week' | 'later' | 'no_date'

/** A calendar bucket unit, finest first. */
export type CalendarUnit = 'day' | 'week' | 'month' | 'year'

/**
 * `buckets:` in its mapping form: one section per calendar unit. `for`
 * (`<n>d`, with `by: day`) gives the next n days one by one, then `then`
 * sections, or one "later" section.
 */
export interface CalendarBuckets {
  by: CalendarUnit
  for?: string
  then?: Exclude<CalendarUnit, 'day'>
  order?: 'asc' | 'desc'
}

/** The fixed calendar sections `labels:` may rename. */
export type CalendarFixedBucket = 'overdue' | 'today' | 'tomorrow' | 'later' | 'no_date'

/**
 * A list's `group_by:`. The server always sends the mapping form, with
 * `max_rows` already defaulted, so the SPA holds no copy of the default.
 */
export interface ListGroupBy {
  /** The property to group on. Absent when grouping on `relation`. */
  property?: string
  /** Groups on a single-valued relation: one section per target (TKT-JO8PN3). */
  relation?: string
  /** Relation from the page anchor that selects and orders the sections. */
  offered_by?: string
  /** Target property that orders the sections when there is no anchor. */
  order_by?: string
  /** Enum property of the target that colours each section through `styles:`. */
  style_from?: string
  /** Restyles enum values. Every declared value still gets a section. */
  groups?: ListGroup[]
  /**
   * Sorts a date property into date sections. Exclusive with `groups`. The
   * string is the relative scheme; the mapping is calendar sections.
   */
  buckets?: 'relative' | 'relative_weeks' | CalendarBuckets
  /** Bucket titles by bucket key; a key left out keeps the English default. */
  labels?: Partial<Record<DateBucket | CalendarFixedBucket, string>>
  /** How many rows a grouped list loads. A grouped list is not paged. */
  max_rows: number
}

/**
 * One group of a list's `groups:`. With `property`, `value` names the enum
 * value it restyles. Without `property` or `relation`, the grouping is
 * computed: `id` names the section, and the server stamps it on each row as
 * `_group` from the group's `condition`.
 */
interface ListGroup {
  value?: string
  id?: string
  condition?: string
  label?: string
  color?: ColorName
}

/**
 * Resolve the raw markdown for a view's top info region. `header` is canonical.
 * Returns '' when unset (a blank/whitespace-only value counts as unset). The
 * caller passes the result through renderMarkdown.
 *
 * `description` is an OPT-IN legacy alias, enabled per call site via
 * `allowDescriptionAlias`. Only lists pass it: there the field predated this
 * feature and was never rendered, so adopting it as an alias avoided rewriting
 * every existing config. Kanban deliberately has no such fallback (TKT-6S331G).
 *
 * The opt-in is a flag rather than a type constraint because TypeScript erases
 * at runtime: a structural parameter would happily read `description` off any
 * object carrying one, and these configs are parsed from the /_config response.
 * Relying on `KanbanConfig` merely lacking the field would make the policy a
 * comment that a later Go `Kanban.Description` field could silently void.
 */
export function viewHeaderMarkdown(
  view: { header?: string; description?: string } | undefined,
  opts: { allowDescriptionAlias?: boolean } = {}
): string {
  const alias = opts.allowDescriptionAlias ? view?.description?.trim() : ''
  return view?.header?.trim() || alias || ''
}

/** Resolve the raw markdown for a view's bottom info region ('' when unset). */
export function viewFooterMarkdown(view: { footer?: string } | undefined): string {
  return view?.footer?.trim() || ''
}

// Helper to get edit form for an entity type
export function getEditFormId(
  schemaStore: { forms: Map<string, FormConfig> },
  entityType: string
): string | undefined {
  for (const [formId, config] of schemaStore.forms) {
    if (config.entity === entityType && config.mode === 'edit') {
      return formId
    }
  }
  // Fallback to any form for this entity type
  for (const [formId, config] of schemaStore.forms) {
    if (config.entity === entityType) {
      return formId
    }
  }
  return undefined
}

export interface FilterControl {
  property?: string
  relation?: string
  // For relation filters: which edge direction the filter follows.
  // `outgoing` (default) pulls option candidates from the relation's `to[*]`
  // types; `incoming` from `from[*]`. Mirrors ListColumn.direction.
  direction?: 'outgoing' | 'incoming'
  label?: string
}

export interface ListColumn {
  property?: string
  relation?: string
  direction?: 'outgoing' | 'incoming'
  /** Shows the face each row was served in, by its label. */
  face?: boolean
  /**
   * A channel type: the column shows a busy indicator while a channel of
   * this type on the row works (TKT-TU3XH4). Lists only, never the first
   * column, and at most one per list.
   */
  busy?: string
  label?: string
  sortable?: boolean
  link?: string
  width?: string
  /**
   * Whether the column stays in a row too narrow for every column (a phone,
   * or beside an open detail panel). Unset keeps the default: enum badges,
   * the face and the busy indicator stay. Lists only.
   */
  primary?: boolean
  /**
   * Renders the property as a checkbox (`toggle`) or switch the user flips
   * in place (TKT-M0AT73B). `on`/`off` are the enum values the two states
   * write (absent for a boolean); `other` is how a row holding a third
   * value shows. Lists only.
   */
  widget?: 'toggle' | 'switch'
  on?: string
  off?: string
  other?: 'disabled' | 'hidden' | 'on'
}

interface ListFilter {
  property: string
  operator?: string
  value?: string
  label?: string
  operators?: string[]
}

// SortSpec is imported from schema.ts

/**
 * Narrows what a Duplicate carries from the source entity (TKT-Z8K2FS).
 *
 * Absent means "carry every visible property" — it is not an opt-in switch, so
 * a type with no block still duplicates. `file` and state-machine properties
 * are excluded regardless, because carrying them yields a broken copy rather
 * than a narrower one.
 */
export interface DuplicateConfig {
  /** Allowlist of property names. Absent means all visible properties. */
  properties?: string[]
}

/** UX bindings for one metamodel entity type. */
export interface EntityViewConfig {
  /** View used to render an entity of this type; falls back to /entity/:type/:id. */
  detail_view?: string
  duplicate?: DuplicateConfig
}

export interface ViewConfig {
  entity: string
  title?: string
  sections: ViewSection[]
}

interface ViewSection {
  type: 'properties' | 'relations' | 'content' | 'custom'
  title?: string
  properties?: string[]
  relations?: string[]
}

export interface KanbanConfig {
  entity: string
  title?: string
  /** A predicate the server applies to the board's cards; see `kanban_id`. */
  condition?: string
  /**
   * `wall` lays the cards out as a wrapping grid: one grid without columns,
   * or with `columns_from` a pile of loose cards above the groups.
   */
  layout?: 'wall'
  /** Markdown rendered above the board. */
  header?: string
  /** Markdown rendered below the board. */
  footer?: string
  // Deliberately no `description`: unlike ListConfig, kanban has no legacy field
  // to adopt as a header alias. Enforced at the call site, which does NOT pass
  // viewHeaderMarkdown's `allowDescriptionAlias` — not by this field's absence,
  // which types alone cannot guarantee at runtime.
  column_property: string
  columns?: KanbanColumn[]
  /** Columns from a single-valued relation instead of an enum (TKT-KJ3Q07). */
  columns_from?: KanbanColumnsFrom
  swimlane_property?: string
  swimlanes?: KanbanSwimlane[]
  /** Cell colours by column value, then lane value (TKT-83S9G0Z). */
  cell_colors?: Record<string, Record<string, KanbanCellColor>>
  card: KanbanCard
  /** Lines under each column heading, such as a count or a sum (TKT-SVLQQ6). */
  column_summary?: Summary[]
  edit_form?: string
  create_form?: string
  /**
   * A title input at the foot of every column and swimlane cell; Enter
   * creates the card (TKT-IP4273S). The server refuses it at load when a
   * required property would be left unset.
   */
  quick_add?: boolean
  /**
   * A control after the last column that adds one, saved through the
   * Configure API (TKT-1X5G3BP). Only offered to a principal who may
   * configure, and only on an inline-enum `column_property` board.
   */
  add_column?: boolean
  filters?: Array<{ property: string; operator: string; value: string }>
  filter_controls?: FilterControl[]
  /** Named query scope; see the field of the same name on ListConfig. */
  query_scope?: string
  /**
   * Batch `llm:` actions offered in the board header (TKT-I2SRNWR). Each runs
   * on the cards the board shows in its expanded columns.
   */
  actions?: string[]
}

/** The aggregate a {@link Summary} computes. */
export type SummaryFunction = 'count' | 'sum' | 'avg' | 'min' | 'max'

/**
 * One aggregate over a set of entities (TKT-SVLQQ6). Mirrors the Go
 * `dataentryconfig.Summary`. The kanban column header is its first user; list
 * footers, group_by headers and dashboard cards are meant to share it. The
 * server validates it: count takes no property, sum and avg need a
 * single-valued integer, min and max also accept a date or datetime.
 */
export interface Summary {
  function: SummaryFunction
  property?: string
  /** Text before the value; the function's name when unset. */
  label?: string
}

interface KanbanColumnsFrom {
  relation: string
  /** Relation from the page anchor that selects and orders the columns. */
  offered_by?: string
  /** Target property that orders the columns when there is no anchor. */
  order_by?: string
  /** Enum property of the target that colours each column through `styles:`. */
  style_from?: string
}

export interface KanbanColumn {
  value: string
  label?: string
  color?: string
  /**
   * Name of an icon from the shared registry (see utils/icons.ts), rendered
   * beside the label. A NAME, never a glyph: an emoji written into `label`
   * renders verbatim, and the SPA never parses one back out of label text.
   */
  icon?: string
  /** Starts the column collapsed; the reader's own choice overrides it. */
  collapsed?: boolean
}

export interface KanbanSwimlane {
  value: string
  label?: string
  /** Icon name; see KanbanColumn.icon. */
  icon?: string
}

/**
 * One cell's colour on a swimlane board. `color` is a tone or a colour name
 * as configured; `class` is the style class the server resolved from it.
 * Without a label, a tone shows its translated name.
 */
export interface KanbanCellColor {
  color: string
  label?: string
  class?: string
}

/**
 * One line of detail on a kanban card or a calendar event chip.
 *
 * Shared by both surfaces deliberately: they render the same thing — a label
 * and a value routed through the dense widget registry — so they take the same
 * config rather than two spellings of it.
 */
export interface KanbanCardField {
  /**
   * The property to show. With `relation` set it names a property of the
   * related entities, shown instead of their titles (TKT-8Z2LT3; kanban only).
   */
  property?: string
  relation?: string
  direction?: 'outgoing' | 'incoming'
  /** `count` shows a relation as the number of related entities, with an icon. */
  display?: 'count'
  /** Shows the number of comments on the card's entity. Stands alone. */
  comments?: boolean
  /**
   * Shows a busy indicator while a channel of this type on the card's
   * entity has its session in a state with status `working`. Names a
   * channel type from realtime.yaml. Stands alone.
   */
  busy?: string
  /** Overrides the displayed name; derived from property/relation when unset. */
  label?: string
  /** Renders the label before the value. Defaults to true when unset, and to false for a busy field. */
  show_label?: boolean
}

/**
 * The label to render for a field.
 *
 * Resolution order: the field's explicit `label:`, then — for a relation — the
 * label authored on the relation type in schema.yaml, then the raw name.
 *
 * The relation lookup matters because a relation id reads like a field name:
 * `belongs-to` on a chip looks like a bug, while the metamodel already carries
 * "belongs to" one lookup away. Properties have no such authored label, and
 * this deliberately does NOT invent one by title-casing `assignee` — labels are
 * authored, never derived (DEC-6C1NAA), so an operator who wants "Assignee"
 * writes it.
 *
 * Nil: `relationLabel` may be omitted; callers without schema access simply get
 * the raw relation name, as before.
 */
export function cardFieldLabel(
  field: KanbanCardField,
  relationLabel?: (relation: string) => string | undefined
): string {
  if (field.label) return field.label
  if (field.comments) return 'comments'
  if (field.busy) return field.busy
  // A related property is labeled by the property: that is the value shown.
  if (field.relation && !field.property) return relationLabel?.(field.relation) || field.relation
  return field.property || ''
}

/** Whether a field's label renders. Unset means true: an unlabelled ambiguous
 * value is worse than a redundant label. */
export function cardFieldLabelShown(field: KanbanCardField): boolean {
  // A busy field's indicator names its channel type to a screen reader, so
  // a default label would say the type twice. It shows only when asked.
  if (field.busy) return field.show_label === true
  return field.show_label !== false
}

/**
 * CalendarConfig is a month/week grid over date-bearing entities.
 *
 * Unlike a kanban it takes a LIST of sources: several entity types on one grid
 * is the point of a calendar, whereas a board groups one type by one property.
 *
 * Defaults (default_view, week_start, day_start, day_end, max_events_per_day,
 * and each source's max_span) are filled in server-side at config load, so the
 * SPA never has to re-implement them and the wire value is never empty.
 */
export interface CalendarConfig {
  title?: string
  /** Markdown rendered above the grid. */
  header?: string
  /** Markdown rendered below the grid. */
  footer?: string
  default_view: CalendarViewKind
  week_start: CalendarWeekStart
  sources: CalendarSourceConfig[]
  /** Extra fields on an event chip. Absent means title only. */
  event?: CalendarEventConfig
  /** Bounds of the week-view hour axis, "HH:MM". */
  day_start: string
  day_end: string
  /** Chips per month-view day cell before collapsing into "+N more". */
  max_events_per_day: number
  edit_form?: string
  create_form?: string
  filter_controls?: FilterControl[]
}

type CalendarViewKind = 'month' | 'week'
type CalendarWeekStart = 'monday' | 'sunday'

/** A named palette token; the theme owns what the colour actually is. */
/**
 * A colour name app.yaml accepts: a hue or one of its aliases. The
 * server's ColorNames (internal/dataentryconfig/colors.go) holds the same
 * names; NAMED_COLORS in utils/styleColors.ts maps each to its dot colour.
 */
export type ColorName =
  | 'grey'
  | 'gray'
  | 'slate'
  | 'red'
  | 'orange'
  | 'amber'
  | 'yellow'
  | 'green'
  | 'teal'
  | 'blue'
  | 'purple'
  | 'violet'

export type CalendarColor = ColorName

/**
 * CalendarSourceConfig projects one entity type onto the grid.
 *
 * Field names match a feed source so a single YAML anchor can serve both a
 * calendar and an ICS feed; `entity` carries the same yaml/json asymmetry as
 * lists and kanbans (yaml `entity_type`, json `entity`).
 */
export interface CalendarSourceConfig {
  entity: string
  /** Name shown in the legend that toggles this source; defaults to `entity`. */
  label?: string
  where?: string[]
  /** Date- or datetime-typed property placing the event on the grid. */
  date: string
  /** Optional end property; always the same kind as `date`. */
  end_date?: string
  summary?: string
  description?: string
  color?: CalendarColor
  /** Days to look back for events starting before the window (with end_date). */
  max_span: number
}

/** CalendarEventConfig is the kanban `card:` analogue for an event chip. It has
 * no title field: the source's `summary` already names the title property. */
interface CalendarEventConfig {
  fields?: KanbanCardField[]
}

/**
 * GanttConfig declares a hierarchical timeline view. Depth is navigated
 * (drill-down) rather than displayed, because the hierarchy relations may be
 * self-referential (a project containing sub-projects, unbounded).
 * Server-normalized: the policy/cap fields always arrive filled.
 */
export interface GanttConfig {
  title?: string
  /** Markdown rendered above the chart. */
  header?: string
  /** Markdown rendered below the chart. */
  footer?: string
  /** Relation types traversed parent-to-child, as one set. */
  hierarchy: string[]
  multi_parent: 'first' | 'error'
  on_cycle: 'error' | 'prune' | 'mark'
  /** Levels expanded on first load; deeper levels reachable by drill-down. */
  default_depth: number
  max_depth: number
  max_nodes: number
  /** Date-role mapping keyed by entity TYPE (one mapping per type). */
  sources: Record<string, GanttSourceConfig>
  /** Extra fields on the hover card. Property fields only (server-enforced). */
  tooltip?: { fields?: KanbanCardField[] }
  filter_controls?: FilterControl[]
}

/** GanttSourceConfig maps one entity type's properties onto the three date
 * roles; each is independently optional. */
interface GanttSourceConfig {
  start?: string
  end?: string
  committed?: string
  where?: string[]
  label?: string
  color?: CalendarColor
}

/** GridConfig declares a spreadsheet-style editor over a mutable record
 * type: a column per day of a week, a row per owner or per value of
 * `row_field`. */
export interface GridConfig {
  title?: string
  records: string
  value: string
  /** A list whose entities own the rows. */
  owners: string
  row_field?: string
}

/** SankeyConfig declares a flow diagram: one column per entity type (or group
 * of types), with the relations between neighbouring columns drawn as ribbons.
 * Server-normalized: `title` and `max_nodes` always arrive filled. */
export interface SankeyConfig {
  title: string
  header?: string
  footer?: string
  /** Entity types per column, left to right. */
  columns: string[][]
  /** Relation types drawn as ribbons. */
  edges: string[]
  types?: Record<string, SankeyTypeConfig>
  max_nodes: number
}

interface SankeyTypeConfig {
  where?: string[]
  label?: string
  /** Property that pins the type's node order; "id" orders by entity id. */
  order?: string
  color?: CalendarColor
  /** Property whose value picks the node's tone. */
  color_by?: string
  /** Related entities drawn as dots beside each node. */
  pips?: SankeyPipsConfig
}

interface SankeyPipsConfig {
  relation: string
  type: string
  label?: string
  color_by?: string
  max: number
}

interface KanbanCard {
  title: string
  subtitle?: string
  fields?: KanbanCardField[]
  /** `note` draws the card as a sticky note without its id. */
  style?: 'note'
}

interface DashboardConfig {
  title?: string
  description?: string
  cards: DashboardCard[]
  /**
   * Set on an entity dashboard: it counts for one entity of this type, the
   * anchor, and is shown as a `scope: root` tab of an entity page.
   */
  entity_type?: string
  /**
   * The validation card toggle as configured: true, false or
   * `{permission}`. Never evaluated here; `/_dashboard` serves the
   * per-principal answer as `DashboardResponse.validation`.
   */
  validation?: ChromeToggle
}

/** A built-in element's toggle in app.yaml (TKT-31822PN). */
type ChromeToggle = boolean | { permission: string }

/**
 * Which built-in entity header buttons the server shows this principal
 * (TKT-31822PN). A UX filter, not access control: the history and pile APIs
 * keep their own ACL.
 */
export interface SidebarHeaderButtons {
  history: boolean
  add_to_pile: boolean
}

/**
 * Which built-in list and search buttons the server shows this principal
 * (`list_buttons:`). A UX filter, not access control.
 */
export interface SidebarListButtons {
  add_to_pile: boolean
}

/** The `records:` block of a `display: line` dashboard card. */
export interface DashboardRecords {
  type: string
  /** One line per owner, in this order; at most 8. */
  owners: string[]
  /** The numeric field folded; absent when `stat` is count. */
  field?: string
  /** Unset means month. */
  bucket?: 'hour' | 'day' | 'week' | 'month'
  /** How far back, such as 90d or 2y; unset means every stored row. */
  range?: string
  /** The statistic per bucket; unset means latest. */
  stat?: 'latest' | 'avg' | 'sum' | 'min' | 'max' | 'count'
}

interface DashboardCard {
  title: string
  /**
   * A `lists:` entry (TKT-2SGPJZ). The card shows the list's rows, and the
   * server computes its value at `/_dashboard/card`. Exactly one of `list`
   * and `query` is set.
   */
  list?: string
  /** A search query the SPA runs through `/_search`. */
  query?: string
  display:
    'count' | 'breakdown' | 'table' | 'matrix' | 'ratio' | 'sum' | 'avg' | 'min' | 'max' | 'line'
  /**
   * A `display: line` card's series (TKT-RK810V7): records of one type for
   * named owners, read from `/_records/{type}/_aggregate`. Set only on a line
   * card, which has no list or query.
   */
  records?: DashboardRecords
  /** The property a sum, avg, min or max card folds over its list's rows. */
  property?: string
  group_by?: string
  /** A matrix card's row property. */
  rows?: string
  /** A matrix card's column property (`columns: <property>` in YAML). */
  matrix_columns?: string
  /** A matrix card's colour property; its last declared value is the most severe. */
  tone_by?: string
  /** A matrix card's colour per tone_by value: a tone or a palette colour. */
  colors?: Record<string, string>
  /** A matrix card's axis titles. The server resolves them into the card value. */
  rows_label?: string
  columns_label?: string
  /** A matrix card's axis order. The server applies it to the card value. */
  rows_order?: 'asc' | 'desc'
  columns_order?: 'asc' | 'desc'
  /** A ratio card's query scope on the list's type. */
  match?: string
  columns?: Array<{ property?: string; relation?: string; label?: string; link?: string }>
  sort?: Array<{ property: string; direction: 'asc' | 'desc' }>
  limit?: number
  /**
   * How much of the dashboard row the tile takes (TKT-H21TYS). Unset means
   * `normal`, one cell. The server rejects any other value at config load.
   */
  width?: 'normal' | 'wide' | 'full'
  /**
   * Leave the card out when its list or query has no rows for this reader.
   * A card that failed to load still shows. The server refuses it on a line
   * card.
   */
  hide_empty?: boolean
  /**
   * Optional ACL permission gating this card's visibility (TKT-53KICM).
   *
   * The SPA does not act on this: the server already omits cards the principal
   * cannot use from `/_dashboard`. It appears here only because `/_config`
   * serves the `dashboard:` block verbatim to everyone, so the type has to
   * describe what arrives. Never filter on it client-side — the SPA reads
   * booleans the server computed, it does not evaluate ACL.
   */
  permission?: string
  /**
   * On an entity dashboard, the relation from the anchor to the card's rows.
   * The server narrows the card's value by it; the SPA only passes the anchor.
   */
  scope?: { relation?: string; direction?: 'outgoing' | 'incoming' }
}

/**
 * The per-principal dashboard payload from `/_dashboard`.
 *
 * Distinct from {@link DashboardConfig}, which is the verbatim config block on
 * `/_config`. `cards` is always an array — a project with no dashboard, an
 * empty `cards:`, and an all-filtered dashboard all arrive as `[]`.
 */
export interface DashboardResponse {
  title?: string
  description?: string
  /** On an entity dashboard every card has a `scope` and needs an anchor. */
  cards: DashboardCardEntry[]
  /**
   * Whether this principal is shown the validation card: the dashboard's
   * `validation:` toggle, resolved by the server (TKT-31822PN). Always false
   * on an entity dashboard. Absent from an older server, where the card
   * shows. A UX filter, not access control.
   */
  validation?: boolean
}

/**
 * A card as `/_dashboard` serves it: its config plus its position in the
 * dashboard's `cards:`, which addresses it on `/_dashboard/card`.
 */
export interface DashboardCardEntry extends DashboardCard {
  index: number
}

/** One group of a breakdown or ratio. An empty value collects unset rows. */
export interface DashboardGroup {
  value: string
  label: string
  count: number
  matched: number
}

/** One row of a table card: its column properties as the reader may see them. */
interface DashboardRow {
  id: string
  type: string
  _title: string
  properties: Record<string, unknown>
  _redacted?: string[]
}

interface DashboardAxisValue {
  value: string
  label: string
}

/** One non-empty matrix cell. `color` is a style class, or absent for neutral. */
export interface DashboardCell {
  row: string
  column: string
  count: number
  color?: string
}

export interface DashboardMatrix {
  row_property: string
  column_property: string
  /** The axis titles: the card's rows_label/columns_label, else the property label or name. */
  row_title: string
  column_title: string
  rows: DashboardAxisValue[]
  columns: DashboardAxisValue[]
  cells: DashboardCell[]
  unplaced?: number
  truncated?: boolean
}

/**
 * The server-computed value of one `list:` card (`/_dashboard/card`).
 * `title`, `display` and `list` echo the card it was computed for.
 * `partial` says a value it groups, colours or shows was hidden on some row.
 */
export interface DashboardCardValue {
  title: string
  display: DashboardCard['display']
  list: string
  total: number
  matched?: number
  groups?: DashboardGroup[]
  rows?: DashboardRow[]
  matrix?: DashboardMatrix
  /** A sum, avg, min or max card's property. */
  property?: string
  /**
   * A sum, avg, min or max card's value: a number for an integer sum,
   * decimal text for a decimal sum or an average, the property's own value
   * for min and max. Absent when no row has a value.
   */
  value?: number | string | boolean
  partial?: boolean
}

/**
 * One priority tier, declared by the operator. List order IS priority order.
 * Served by /_config so the UI can label a band rather than echo a raw id.
 */
/**
 * How much a band's suggestion interrupts. A closed vocabulary rather than
 * styling knobs: the operator declares the volume, the UI decides what that
 * looks like.
 *
 * The levels differ in what the user must do to clear it, not in decoration:
 *
 * - `banner`    must be dealt with — act, snooze or mute. Onboarding, urgent.
 * - `notice`    same place, much quieter; easy to read past on purpose.
 * - `statusbar` you must go looking: a chip that expands on click. The default.
 */
export type NextActionProminence = 'banner' | 'notice' | 'statusbar'

export interface NextActionBand {
  id: string
  label?: string
  /** Defaults to 'statusbar' when unset. */
  prominence?: NextActionProminence
}

/**
 * One affordance on a suggestion: a discriminated union where exactly one of
 * action/set/navigate/snooze/dismiss/acknowledge is set. The server validates
 * that invariant, so the UI can switch on whichever field is present.
 */
/** One choice in a pick_one affordance, resolved server-side at render time. */
export interface NextActionPickOption {
  entity_id: string
  label: string
}

export interface NextActionOffer {
  label?: string
  /**
   * A render-time option list. The offer carries only the operator's config;
   * the live options arrive in the suggestion's `pick_options`, keyed by this
   * offer's index — the server resolves them through the same ACL-gated path
   * as the suggestion itself.
   */
  pick_one?: { query: string; limit?: number; action: string }
  action?: string
  set?: Record<string, string>
  confirm?: boolean
  navigate?: string
  snooze?: string[]
  dismiss?: boolean
  acknowledge?: boolean
}

/**
 * The one suggestion to show. Arrives FULLY RESOLVED — message already
 * interpolated, affordances attached — so the UI renders it rather than
 * re-deriving anything. The rules themselves are deliberately not served.
 */
export interface NextActionSuggestion {
  source: string
  band: string
  entity_id?: string
  /**
   * Opaque key component from the source's key_props. Echo it back verbatim
   * on feedback — it is part of the suggestion key, so omitting it stores a
   * snooze under a key the server never checks.
   */
  variant?: string
  message: string
  actions?: NextActionOffer[]
  /** Live pick_one options, keyed by the offer's index in `actions`. */
  pick_options?: Record<string, NextActionPickOption[]>
}

export interface NextActionResponse {
  suggestion: NextActionSuggestion | null
  /**
   * The entity type whose changes can change this page's answer. Set only
   * when a context source can apply here; the client re-resolves on a change
   * of that type and no other.
   */
  context_type?: string
  /**
   * Every entity type whose changes can change this page's answer: the
   * context type, and the flow run type when a flow_tasks source can apply.
   * Supersedes `context_type`.
   */
  refresh_types?: string[]
}

/** How a user answered a suggestion. */
export type NextActionFeedbackKind = 'snooze' | 'dismiss' | 'mute' | 'unmute' | 'shown' | 'seen'

export interface AnalyzeIssue {
  entityId: string
  entityType: string
  /** Optional headline shown when the row has no entity (e.g. validation rule name). */
  title?: string
  message: string
  /**
   * Per-entity explanation a Lua validation rule returned for THIS entity:
   * which of the rule's several possible defects it has, and what to do
   * about it. Shown alongside `message`, which stays the rule's own
   * description and is identical across the rule's rows. Absent on every
   * row that is not a Lua-rule violation.
   */
  ruleMessage?: string
  severity: 'error' | 'warning'
  checkType: string
  /**
   * Optional structured specifics about why the issue fired, beyond the
   * flat message. For content required-headers violations it lists the
   * missing exact headers. Absent on rows with no structured detail;
   * the message cell reveals it in an expandable detail row.
   */
  detail?: string[]
  /**
   * Present only on validation script-error rows. Carries the same
   * envelope as the action surface so the UI can branch: rows with
   * scriptError open ScriptErrorDialog instead of navigating.
   */
  scriptError?: ScriptError
}

export interface AnalyzeResult {
  errors: number
  warnings: number
  issues: AnalyzeIssue[]
  byCheck: Record<string, number>

  /**
   * Names of checks that found MORE issues than they returned. Each check
   * is capped server-side (TKT-1ESTYJ), so `byCheck` for a listed check is
   * the cap, not the true total.
   *
   * Omitted by the server when nothing was truncated, so it is optional —
   * and older servers never send it at all.
   */
  truncatedChecks?: string[]
}

export interface NavigationEntry {
  // Direct item fields
  label?: string
  list?: string
  /** `true` for the default dashboard, or the name of one under `dashboards:`. */
  dashboard?: boolean | string
  kanban?: string
  calendar?: string
  search?: boolean
  settings?: boolean
  analysis?: boolean
  action?: string
  /** Names a standalone document (one configured without an entity_type). */
  document?: string
  /** Names a page under `pages:`. */
  page?: string
  /** Global named permission required for this entry to appear in the sidebar.
   *  The SPA does not act on it — the server already omits filtered entries
   *  from /_sidebar, which is what the menu is built from. Present here only
   *  because /_config serves the navigation tree verbatim. */
  permission?: string
  icon?: string
  /** Entity type listed by an `entities:` entry (TKT-PEKL8L). */
  entities?: string
  /** Query scope for an `entities:` entry. */
  query_scope?: string
  /** Link order for an `entities:` entry. */
  sort?: SortSpec[]
  // Group fields
  group?: string
  collapsed?: boolean
  /** Fills the group with one entry per row of a list. */
  items_from?: {
    list: string
    page?: string
    limit?: number
    initial?: { property?: string; relation?: string; direction?: 'outgoing' | 'incoming' }
  }
  items?: NavigationEntry[]
}

// Sidebar API types (denormalized navigation)
export interface SidebarItem {
  label: string
  href?: string
  /** Glyph name, or the reserved 'none' when the author suppressed the icon.
   * Sent as 'none' rather than empty because the field is omitempty on the
   * wire: an empty string would be dropped and become indistinguishable from
   * an entry that never had an icon. */
  icon?: string
  /** The glyph this entry's kind would have produced, sent only when `icon`
   * suppresses it. The collapsed sidebar falls back to this, since a row with
   * neither icon nor label is invisible but still clickable. */
  derivedIcon?: string
  action?: string
  /** Set on a `pile:` entry: the name of the user's own pile the row opens
   * in the flyout. `href` is empty. */
  pile?: string
  /** Set on an `entities:` entry (TKT-PEKL8L): the list query whose rows
   * become one link each. `label` and `href` are empty on such an item; the
   * rows supply both. */
  entities?: SidebarEntities
  /** Set when the entry slides its list out of the sidebar instead of
   *  navigating (`open: flyout`). `href` still names the list's page. */
  flyout?: { list: string }
  /**
   * Set when the entry declares `status:` rules. Keys the entry's marker in
   * `/_nav_status`, which carries the per-principal counts this config must not.
   */
  status_key?: string
  /** `main` on an entry a phone keeps in reach as a tab (`weight: main`). */
  weight?: 'main'
  /**
   * Never in `/_sidebar`: filled in the browser from `/_nav_items` for a
   * generated entry, whose count and children are per principal.
   */
  status?: NavItemStatus
  /** Never in `/_sidebar`; see `status`. */
  children?: SidebarItem[]
  /**
   * The letter badge of an entry generated from a list row (`items_from:`).
   * Never on the wire from `/_sidebar`: it comes per principal from
   * `/_nav_items`.
   */
  initial?: string
}

/** The list query behind an `entities:` sidebar entry, in the list
 * endpoint's own parameter grammar. */
export interface SidebarEntities {
  type: string
  /** Sent as `?query_scope=`; absent applies the type's default scope. */
  query_scope?: string
  /** Effective order in `sort=` grammar (`title,-due`); absent = id order. */
  sort?: string
}

export interface SidebarGroup {
  group?: string
  collapsed?: boolean
  items: SidebarItem[]
  /**
   * Set on a group that declares `items_from:`. Its entries are entity
   * titles, so the sidebar carries none: `items` is empty and the group is
   * filled from `/_nav_items` under this key.
   */
  items_key?: string
  /** The entity page each generated entry opens. Absent: the entry opens the entity. */
  items_page?: string
  /** The list the generated entries come from, for a link to all of its rows. */
  items_list?: string
  /** The entity page each child entry opens. Absent: a child opens the entity. */
  items_child_page?: string
  /**
   * Set when the group offers to create a row of its list (`items_from.create`)
   * and the principal may. The server re-authorizes the create.
   */
  items_create?: SidebarCreate
}

export interface SidebarData {
  app: AppConfig
  navigation: SidebarGroup[]
  /** URL of the user-uploaded sidebar logo (with cache-busting query
   *  parameter), or null/undefined when no logo is set. */
  logoUrl?: string | null
  /**
   * Entity type → form id for inline creation from a relation field.
   * A type is present only when the principal may create it AND a create
   * form resolves for it, so presence alone is the affordance — no
   * client-side permission arithmetic, and no reimplementation of the
   * server's form-resolution ordering.
   *
   * Rides on the sidebar because it is the one boot-time payload that is
   * principal-scoped (`_config` is pinned principal-independent;
   * `_schema` is a pure metamodel projection).
   *
   * A UI hint only: the create POST re-authorizes.
   */
  inline_create?: Record<string, string>
  /**
   * The spaces this principal may enter, in config order (TKT-GNKR5H).
   * Absent when the config declares no `spaces:`.
   */
  spaces?: SidebarSpace[]
  /** The space the server resolved for this request; `navigation` is its. */
  space?: string
  /** The current space's Create menu: types the principal may create. */
  create?: SidebarCreate[]
  /** The current space's quick create actions (`quick_create:`), filtered as
   * `create` is. `label` is absent when the config gives none. */
  quick_create?: { type: string; label?: string; type_label: string; form: string }[]
  /**
   * The built-in sidebar rows that `builtins:` leaves out for this principal,
   * in the current space or the top-level sidebar. Absent when every row is
   * shown. A UX filter: the pages behind the rows stay reachable by URL.
   */
  hidden_builtins?: BuiltinRow[]
  /**
   * The rows the same sidebar leaves out on a phone-sized screen
   * (`hidden_on_phone:`). Absent when no row sets it.
   */
  phone_hidden_builtins?: BuiltinRow[]
  /**
   * Every page of `pages:`, keyed by page id, with the tabs this principal
   * may see (TKT-ITQ0HL). Absent when the config declares no pages.
   */
  pages?: Record<string, SidebarPage>
  /**
   * Whether piles are offered to this principal (TKT-K3RJLH): the service is
   * wired and the principal has an owner identity. Absent from a server
   * without piles, which hides every piles affordance.
   */
  piles_available?: boolean
  /** The `piles:` block of app.yaml; null or absent when not declared. */
  piles?: PilesConfig | null
  /** The audit views this principal is offered; absent from an older server. */
  audit?: SidebarAudit
  /**
   * The `header_buttons:` toggles resolved for this principal (TKT-31822PN).
   * Absent from an older server, where every button shows.
   */
  header_buttons?: SidebarHeaderButtons
  /**
   * The `list_buttons:` toggles resolved for this principal. Absent from an
   * older server, where every button shows.
   */
  list_buttons?: SidebarListButtons
}

/**
 * A page of `pages:` as `/_config` serves it: every tab, gated ones included.
 * The tabs a principal may see come from the sidebar's `pages`.
 */
export interface PageConfig {
  /** Set when a row dropped on an entry for this page's entity gets values. */
  assign?: AssignConfig
  label: string
  icon?: string
  entity_type?: string
  badge?: string
  /** `steps` draws the tabs as numbered steps; absent or `tabs` is a tab bar. */
  mode?: PageMode
  tabs: Array<{
    id: string
    label: string
    icon?: string
    permission?: string
    /** The question a step shows above its view. Only on a steps page. */
    prompt?: string
    list?: string
    kanban?: string
    calendar?: string
    gantt?: string
    sankey?: string
    /** `true` for the default dashboard, or the name of one under `dashboards:`. */
    dashboard?: boolean | string
    document?: string
    detail?: boolean
    scope?: { root?: boolean; relation?: string; direction?: 'outgoing' | 'incoming' }
  }>
}

/** How a page shows its tabs (TKT-35BY3PE). */
type PageMode = 'tabs' | 'steps'

/** The kind of view a page tab shows; the route name of its standalone view. */
export type PageTabView =
  | 'list'
  | 'kanban'
  | 'calendar'
  | 'gantt'
  | 'document'
  | 'dashboard'
  | 'detail'

/** A walk scope spans multiple edges, so it cannot use a single relation's row order. */
export const PAGE_TAB_SCOPE_ALONG = 'along'

/** One tab of a page that this principal may see. */
export interface SidebarPageTab {
  id: string
  label: string
  icon?: string
  view: PageTabView
  /** The id of the view the tab shows: the name of a named dashboard, absent for the default one. */
  target?: string
  /**
   * How a tab of an entity page narrows to the page's entity: `relation`
   * keeps the rows the entity reaches over `relation` in `direction` (from
   * the entity's side), `along` keeps the rows a walk from the entity
   * reaches, `root` starts a gantt at the entity. The server applies the
   * narrowing from its own config; the SPA only names the tab.
   */
  scope?: 'relation' | typeof PAGE_TAB_SCOPE_ALONG | 'root'
  relation?: string
  direction?: 'outgoing' | 'incoming'
  /** The question shown above the view on a steps page. */
  prompt?: string
  /** On a steps page, the step shows the list's rows one at a time (TKT-M07C97Y). */
  walk?: boolean
  /**
   * The step has a `done_when` check. The verdict is per principal and comes
   * from `/_page_status`, never from the sidebar (TKT-MWZF0UO).
   */
  done_check?: boolean
  /**
   * Per entity type, the relation a row created while this tab is open is
   * linked to the page's entity over. The space's Create menu uses it.
   */
  links?: SidebarPageLink[]
}

/**
 * Where a walking step stands (TKT-M07C97Y). `loading` until the first
 * answer, `empty` for a list with no rows, `missing` for an `?item=` the
 * list does not hold (removed, hidden, or never in it), `error` for a read
 * that failed otherwise, `ready` with a position.
 */
export type StepWalkState = 'off' | 'loading' | 'empty' | 'missing' | 'error' | 'ready'

/** A row of `type` is linked to the page's entity over `relation`, seen from the entity. */
export interface SidebarPageLink {
  type: string
  relation: string
  direction: 'outgoing' | 'incoming'
}

/** A page with the tabs this principal may see, in config order. */
export interface SidebarPage {
  label: string
  icon?: string
  /**
   * Set on an entity page, which shows one entity of this type and is
   * addressed as `/p/<page>/<entity>/<tab>`.
   */
  entity_type?: string
  /** The entity's property the header shows as a pill beside its title. */
  badge?: string
  /**
   * The page replaces its type's detail screen: the entity route opens its
   * `detail` tab instead (TKT-PUIG4HD).
   */
  replaces_detail?: boolean
  /** `steps` on a page that draws its tabs as numbered steps; absent for a tab bar. */
  mode?: 'steps'
  tabs: SidebarPageTab[]
}

/**
 * The entity page tab a view is shown in: the page and tab ids the server
 * resolves the scope from, and the anchor entity. `ref` is the address of
 * the anchor's face on screen (`ID@face` on a faced type), which a write
 * linking to the anchor names.
 */
export interface PageScope {
  page: string
  tab: string
  entity: string
  ref?: string
}

/** One entry of the space switcher. `home` is an unprefixed SPA path. */
export interface SidebarSpace {
  id: string
  label: string
  icon?: string
  home: string
}

/**
 * A built-in sidebar row, the as-of picker in the sidebar header, or the
 * Shortcuts, Settings and About buttons in the sidebar footer, as `builtins:`
 * in app.yaml names it.
 */
export type BuiltinRow =
  | 'search'
  | 'inbox'
  | 'flow_tasks'
  | 'flow_runs'
  | 'analysis'
  | 'as_of'
  | 'shortcuts'
  | 'settings'
  | 'about'

/** One row of a space's Create menu. */
export interface SidebarCreate {
  type: string
  label: string
  form: string
}

// Document config, mirroring the Go `dataentryconfig.DocumentConfig` that
// /_config serves verbatim. Exactly one of `command` / `script` is set
// (enforced server-side).
export interface DocumentConfig {
  title?: string
  /** Entity type this document applies to (for frontend filtering).
   *  ABSENT means a standalone document: it renders at /document/:name with
   *  no entry entity, rather than being attached to one. */
  entity_type?: string
  command?: string
  script?: string
  timeout?: number
  /** Global named permission required to render this document, if any.
   *  Present here because the config is not secret; the SPA does not act on
   *  it — the render endpoint enforces it and returns 403. */
  permission?: string
  edit?: DocumentEdit
}

// DocumentEdit configures the Edit button on the full-page document view.
// Both fields are required when the parent block is present (validated server-side).
interface DocumentEdit {
  form: string
  label: string
}

// Response from document render API
export interface DocumentRenderResponse {
  html: string
  cached: boolean
  entity_ids: string[] // IDs of entities involved in this document (for SSE filtering)
}

// Command available for a page context
//
// No auto_open: TKT-93FUCV removed the server-side launcher it selected, and
// the server no longer sends the field. Command output files are downloaded by
// explicit click.
export interface Command {
  id: string
  label: string
  confirm?: string
  context: 'entity' | 'list' | 'view' | 'global'
}
