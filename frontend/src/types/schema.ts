export interface Schema {
  entities: Record<string, EntityType>
  relations: Record<string, RelationType>
  types: Record<string, CustomType>
  // Every DECLARED world plus the implicit `default`, each marked with
  // whether THIS caller may select it (TKT-WRLDAPI item 1). Absent on a
  // server too old to compute it.
  //
  // The declared SET is principal-independent — world names are
  // operator-authored schema.yaml config, so their existence is already
  // disclosed and the server does not filter them per principal. Only
  // `readable` varies by caller.
  worlds?: Record<string, WorldInfo>
  // The declared worlds in schema.yaml order, which a JSON object cannot
  // carry. Absent when the schema declares no worlds.
  world_order?: string[]
  // What the deployment supports. atomic_batch: POST /api/v1/_batch is
  // served (the store rolls a failed write back). The server always sends
  // it; it is optional for a server too old to. as_of: reads take
  // `?as_of=` and answer for a past instant. git: GET /_git/status has a
  // status. flows: the project declares flows and /_flows answers.
  capabilities?: { atomic_batch: boolean; as_of?: boolean; git?: boolean; flows?: boolean }
  // Abstract root types, keyed by name. An abstract type stores no
  // entities; its concrete variants appear in `entities` with `extends`
  // set. For integrations; the SPA does not read it.
  abstract?: Record<string, AbstractType>
}

// AbstractType mirrors v1.AbstractType: the shared shape its variants
// inherit, and the variants' names.
interface AbstractType {
  label?: string
  description?: string
  variants: string[]
  properties: Record<string, PropertyDef>
}

// WorldInfo mirrors v1.World. See internal/dataentry/schemaworlds.go.
export interface WorldInfo {
  // The operator's display name for the world (`label:`). Absent means the
  // name is shown. The name stays the address (`?world=`).
  label?: string
  // Left out of the world switcher (`hidden: true`). Presentation only: the
  // world is still selectable through `?world=` and the API.
  hidden?: boolean
  select?: string[]
  overrides?: Record<string, string[]>
  otherwise?: string
  // Faces this world is the canonical home of — the operator's tie-break when
  // several worlds head the same face for a type (TKT-MFVH03). Absent for an
  // unambiguous schema, which is the normal case.
  //
  // It can only CONFIRM the chains: the server refuses at load a claim on a
  // face the world does not head, so a client may trust a claimed face is one
  // this world leads.
  primary_for?: string[]
  // Operator-authored text announcing this world ("DRAFT — not in force").
  // Empty/absent means announce nothing — a language world needs no banner.
  banner?: string
  // The operator's wording for what this world changes on a screen
  // (TKT-5SZG2L). Each entry is optional and an absent one renders NOTHING:
  // the app has no sentence of its own for any of them. Placeholders
  // `{face}`, `{world}`, `{title}` — see utils/worldText.
  messages?: WorldMessages
  // Behaviour for an entity with no face in this world: `redirect` names the
  // world the app navigates to instead of rendering the page.
  on_absent?: { redirect?: string }
  // The face a create issued from this world lands on (`create:`). Absent
  // when the world declares none; a create form on a faced type then asks
  // for a face.
  create?: string
  // Whether this caller may select the world via `?world=`.
  //
  // A UI HINT about SELECTION, never a boundary: the server re-checks the
  // grant on every request, and a denial is served as an EMPTY RESULT rather
  // than a 403 — deliberately, so it stays indistinguishable from a world
  // holding nothing readable. That is exactly why a client should respect
  // this flag: ignoring it means offering a world that silently returns
  // nothing, which reads as "nothing is published yet".
  //
  // Never omitted by the server (no `omitempty`), so `false` is
  // distinguishable from a server too old to compute it.
  readable: boolean
  // Marks the implicit default world. Spelled as a flag so a client need not
  // hardcode the reserved name.
  default?: boolean
}

export interface EntityType {
  label: string
  label_plural?: string
  plural?: string
  description?: string
  // The property the display title is read from, when it is a single
  // property. Absent for a templated `display_property` or a type with no
  // candidate, where the title is derived and so cannot be edited in place.
  primary?: string
  id_type?: 'short' | 'sequential' | 'manual'
  id_prefix?: string
  id_prefixes?: string[]
  properties: Record<string, PropertyDef>
  default_sort?: SortSpec[]
  color?: string
  border_color?: string
  // Declared content-state coordinates for this type, keyed by the face
  // name. Absent for the common faceless type. Mirrors v1.EntityType.
  //
  // SCHEMA, not data: which faces the TYPE declares, never which faces a
  // given entity holds. `_faces` on an entity response answers that.
  faces?: Record<string, FaceInfo>
  // Whether this type accepts comments (TKT-FIO205). Policy, not permission:
  // it decides whether to render a comment affordance at all, never whether
  // the current user may use it — the server re-authorizes every call, so a
  // UI that shows the box to someone without `comment:add` gets a 403, not a
  // write.
  commentable?: boolean
  // The namespace of a type declared in an included file (`isms` for
  // `isms.task`). Absent for a root type.
  namespace?: string
  // The abstract root type this variant extends. Absent when it extends none.
  extends?: string
}

// FaceInfo mirrors v1.FaceDef — one declared content state of a type.
//
// No face is addressed by the bare id (BUG-HC6I2T): a face's declared name IS
// its stored coordinate, so a type declaring faces has no unsuffixed row and
// every address names a face.
interface FaceInfo {
  // The operator's display text for this face ("Nederlands" for `nl`).
  // Absent means fall back to the face name, which is itself
  // operator-authored config and so an honest, if terse, display string.
  label?: string
  // The operator's chrome text about this face (TKT-5SZG2L). Absent renders
  // nothing; the app has no sentence of its own.
  //
  // The two entries differ in WHO they are about. `read_only` is about the
  // reader — the note for a page or form showing this face while they may
  // not write it, so it appears only when they may not. `notice` is about
  // the document — that a draft is not in force, which holds whoever is
  // looking, including the editor who may rewrite it (TKT-NLWZLX). Both may
  // be declared on one face; the detail page renders `notice` first.
  messages?: { read_only?: string; notice?: string }
}

// WorldMessages mirrors v1.WorldMessages. See WorldInfo.messages.
interface WorldMessages {
  // Detail-page note for an entity with no face in the world.
  absent?: string
  // List/board note for a type that declares faces.
  projection?: string
  // Badge text for a stand-in row or card; absent means no badge.
  stand_in?: string
}

// A property's display format. More formats may join; at most one applies.
interface PropertyDisplay {
  // ISO 4217 code: the integer or decimal renders as money in the reader's
  // locale.
  currency?: string
  // The string renders as a link through the url widget (TKT-0101IO4).
  link?: boolean
  // The text the link shows instead of the URL (TKT-IO9PTLD).
  link_text?: string
  // The file property is an image: previewed on the form and detail view,
  // a thumbnail in list rows (TKT-WG1410D).
  image?: boolean
}

export interface PropertyDef {
  label?: string
  type:
    | 'string'
    | 'date'
    | 'datetime'
    | 'integer'
    | 'decimal'
    | 'boolean'
    | 'enum'
    | 'file'
    | 'rrule'
    | 'external_ref'
    | 'rows'
  required?: boolean
  values?: string[]
  // Optional display labels keyed by enum value. Display-only: the stored/
  // submitted value stays the raw value; labels never become wire identities.
  labels?: Record<string, string>
  default?: string
  description?: string
  format?: string
  list?: boolean
  // For `integer` and `decimal` properties: the inclusive value bounds, if
  // declared. They are whole numbers.
  // For `file` properties: `max` is the maximum attachments (default 1).
  // Above 1 the property holds several files and the widget switches to
  // add-mode.
  min?: number
  max?: number
  // For `decimal` properties: the most digits allowed after the point.
  scale?: number
  // For `external_ref` properties: the external system the ref points into.
  system?: string
  // How the value renders for reading (TKT-SVLQQ6). Inputs stay plain.
  display?: PropertyDisplay
  // For `rows` properties: the most rows and the typed fields of a row.
  rows?: { max: number; fields: Record<string, PropertyDef> }
}

export interface RelationType {
  label: string
  description?: string
  from: string[]
  to: string[]
  inverse?: InverseDef
  symmetric?: boolean
  min_outgoing?: number
  max_outgoing?: number
  min_incoming?: number
  max_incoming?: number
  properties?: Record<string, PropertyDef>
  orderable?: RelationOrderable
  // 'content' when each edge belongs to one face of its source; absent for
  // an identity-scoped relation, whose edges belong to the entity.
  scope?: 'content'
  // The target of an edge is part of its source (TKT-QO14GB): it is shown on
  // the source's page and deleted with it.
  owning?: boolean
  // A scoped relation (TKT-5GK80Q9) may only point to targets owned by the
  // target of its `within` relation. `on_change` says what a change of that
  // scope does to a stale edge; `scope_owners` maps each target type to the
  // owning relation that holds it.
  within?: string
  on_change?: 'clear' | 'reject'
  scope_owners?: Record<string, string>
}

interface RelationOrderable {
  outgoing?: boolean
  incoming?: boolean
}

// Reserved property names that hold managed ordering values on a relation.
// These match the names the backend writes; the frontend never spells
// other strings for ordering.
export const ORDER_PROPERTY_OUT = '_order_out'
export const ORDER_PROPERTY_IN = '_order_in'

interface InverseDef {
  id: string
  label?: string
}

export interface CustomType {
  values: string[]
  // Optional display labels keyed by value. Display-only; see PropertyDef.labels.
  labels?: Record<string, string>
  default?: string
  // The declared transition edges, value → values it may move to, for a type
  // that is a state machine (TKT-M0AT73B). A UI hint.
  moves?: Record<string, string[]>
}

export interface SortSpec {
  property: string
  direction: 'asc' | 'desc'
}

export interface Template {
  name: string
  properties: Record<string, unknown>
  content: string
  relations: TemplateRelation[]
}

interface TemplateRelation {
  relation: string
  target: string
}

// isNumericProperty reports whether a property holds a number: an `integer`
// or a `decimal` (TKT-DTUAG3U). Number inputs and number formatting key on it.
export function isNumericProperty(def?: Pick<PropertyDef, 'type'>): boolean {
  return def?.type === 'integer' || def?.type === 'decimal'
}
