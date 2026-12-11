import { api } from './client'
import type { NextActionPlacement } from '@/utils/nextActionPlacement'
import type {
  Entity,
  CreateEntity,
  ListResponse,
  ListParams,
  ListQueryScope,
  AnalyzeResult,
  Template,
  RelationEntry,
  ModernRelationsField,
  NextActionResponse,
  NextActionSuggestion,
  NextActionFeedbackKind,
  Preconditions,
  RelationPosition,
} from '@/types'
import { warnIfMissingActions } from '@/utils/affordancesWarning'
import { ApiError } from './errors'
import type { RowOp } from '@/utils/rowOps'

// Type → URL-path-segment (plural) registry. The API layer is a pure HTTP
// boundary; it must not import a Pinia store (the producer/consumer
// inversion the project's AGENTS.md warns against, BUG-style B1a). The
// schema store calls registerEntityPlurals() once on load with the
// metamodel's plurals, before any view fires an entity request.
const pluralRegistry = new Map<string, string>()

export function registerEntityPlurals(plurals: Map<string, string>): void {
  pluralRegistry.clear()
  for (const [type, plural] of plurals) pluralRegistry.set(type, plural)
}

// For tests that exercise the API layer without the schema store.
export function _setEntityPluralForTest(type: string, plural: string): void {
  pluralRegistry.set(type, plural)
}

export function _resetEntityPluralsForTest(): void {
  pluralRegistry.clear()
}

export function getPlural(type: string): string {
  const plural = pluralRegistry.get(type)
  if (!plural) {
    // Fail fast instead of fabricating a URL (`category` → `/categorys`
    // would 404 confusingly). An unknown type here means the schema
    // wasn't loaded or the caller passed a typo.
    throw new Error(`unknown entity type "${type}" — no registered plural`)
  }
  return plural
}

export async function listEntities(
  type: string,
  params?: ListParams,
  signal?: AbortSignal
): Promise<ListResponse<Entity>> {
  const path = `/${getPlural(type)}`
  const res = await api.get<ListResponse<Entity>>(path, params as Record<string, unknown>, signal)
  warnIfMissingActions(res, path)
  return res
}

/**
 * One page of a list with several entity types (`entities` on its config).
 * Each row carries its own type. The server merges the per-type reads in the
 * list's sort order and sums their totals.
 */
export async function listRows(
  listId: string,
  params?: ListParams,
  signal?: AbortSignal
): Promise<ListResponse<Entity>> {
  return api.get<ListResponse<Entity>>(listRowsPath(listId), params as Record<string, unknown>, signal)
}

/** The path of listRows(listId). */
export function listRowsPath(listId: string): string {
  return `/_lists/${encodeURIComponent(listId)}/rows`
}

/**
 * True for the 400 a list read gets when it filters or sorts on a property
 * the reader cannot see on every row (BUG-WJSYQT). The server refuses rather
 * than computing over the hidden value.
 */
export function isPropertyNotVisible(err: unknown): err is ApiError {
  return (
    err instanceof ApiError &&
    err.status === 400 &&
    !!err.problem?.type.endsWith('/property_not_visible')
  )
}

/** A list read whose sort the server refused, read again without it. */
export interface SortDropped {
  /** The `sort` param the server refused, as sent. */
  sort: string
  /** The server's explanation, naming the property. */
  reason: string
}

/**
 * Runs a list read; when the server refuses its sort because the reader
 * cannot see a sorted property, reads again once without the sort and
 * reports what was dropped.
 *
 * A configured list's `default_sort` and `group_by` reach the server as its
 * sort, so without this one hidden property in the list's config would turn
 * the whole list into an error for that reader. Dropping a sort only changes
 * the order. A refused FILTER is not dropped: that would widen the list past
 * what it is configured to show, so the error stands. The problem body says
 * which use was refused, so only a refused sort is retried.
 */
export async function withSortFallback<T>(
  params: ListParams,
  read: (params: ListParams) => Promise<ListResponse<T>>
): Promise<ListResponse<T> & { sortDropped?: SortDropped }> {
  try {
    return await read(params)
  } catch (err) {
    if (!params.sort || !isPropertyNotVisible(err) || err.problem?.use !== 'sort') throw err
    const { sort, ...unsorted } = params
    const res = await read(unsorted)
    return { ...res, sortDropped: { sort, reason: err.message } }
  }
}

// listAllEntities pages: a runaway guard, not a working limit. 50 pages at
// the server's per_page cap of 100 is ~5,000 entities — far past a usable
// board. On cap hit the merged meta keeps has_more: true so the consumer
// can tell the user the set is incomplete instead of silently truncating.
const MAX_LIST_ALL_PAGES = 50

/**
 * Fetches EVERY page of a collection and merges them into one ListResponse.
 * A single listEntities call returns one PAGE (server default 25, cap 100);
 * consumers that render the complete set client-side — the kanban board
 * partitions all entities by column property — silently drop page 2+ if
 * they treat that page as the full set (BUG-5OAQUG).
 *
 * Contract:
 * - Response-driven paging: follows meta.has_more / meta.page and assumes
 *   nothing about whether the requested per_page was honored (the server
 *   silently falls back to 25 on out-of-range values).
 * - data is deduped by entity ID (later page wins). Pages are fetched
 *   sequentially against a live store; a write landing between fetches
 *   shifts offsets, and a duplicated ID would break v-for keys and the
 *   optimistic-list helpers. Entities that slip BETWEEN pages the same way
 *   are healed by the SSE invalidation that write also triggers.
 * - included maps are merged (later page wins, same rule as data);
 *   _actions comes from the first page; meta reports the merged set
 *   (page 1, per_page = data.length) with has_more true only when the
 *   fetch stopped before the server ran out of pages.
 * - signal aborts the loop between pages as well as in-flight: Pinia
 *   Colada aborts it when a refetch supersedes this call (drag-drop
 *   settle, SSE echo), and without it a superseded loop would keep
 *   paging to the cap producing a result the cache discards.
 * - maxRows stops the loop once that many rows are in hand, and trims the
 *   last page to it. A grouped list sets it from `group_by.max_rows`. Rows
 *   left behind report as has_more, the same signal the page cap gives.
 */
export async function listAllEntities(
  type: string,
  params?: ListParams,
  signal?: AbortSignal,
  options?: { maxRows?: number }
): Promise<ListResponse<Entity>> {
  const maxRows = options?.maxRows ?? Number.POSITIVE_INFINITY
  const byId = new Map<string, Entity>()
  const included: Record<string, Entity> = {}
  let first: ListResponse<Entity> | undefined
  let res: ListResponse<Entity>
  let page = 1

  for (let fetched = 1; ; fetched++) {
    res = await listEntities(type, { ...params, page, per_page: 100 }, signal)
    first ??= res
    for (const e of res.data) byId.set(e.id, e)
    Object.assign(included, res.included)
    if (!res.meta.has_more || fetched >= MAX_LIST_ALL_PAGES || byId.size >= maxRows) break
    // Defensive: has_more with an empty page would otherwise spin to the
    // cap re-fetching nothing. Break and keep has_more so the anomaly is
    // visible to the consumer rather than silently reported as complete.
    if (res.data.length === 0) break
    page = res.meta.page + 1
  }

  const all = [...byId.values()]
  const data = all.length > maxRows ? all.slice(0, maxRows) : all
  return {
    data,
    included,
    _actions: first._actions,
    meta: {
      total: res.meta.total,
      page: 1,
      per_page: data.length,
      has_more: res.meta.has_more || data.length < all.length,
      // Every page of one read carries the same order, so the first's holds.
      ...(first.meta.relation_order ? { relation_order: first.meta.relation_order } : {}),
    },
  }
}

// getEntity reads one entity. `world` selects which face is served, and it
// COMBINES with `include`: TKT-WRLDAPI item 4 made neighbor resolution
// world-scoped, so an included peer is that world's face of the neighbor and a
// neighbor with no face in the world is simply absent.
//
// The two were mutually exclusive until then (422 world_include_unsupported),
// which is why callers may still carry code shaped around avoiding the
// combination.
export async function getEntity(
  type: string,
  id: string,
  params?: { include?: string; fields?: string; world?: string },
  signal?: AbortSignal
): Promise<Entity> {
  const path = `/${getPlural(type)}/${id}`
  const res = await api.get<Entity>(path, params, signal)
  warnIfMissingActions(res, path)
  return res
}

export async function createEntity(type: string, entity: CreateEntity): Promise<Entity> {
  const path = `/${getPlural(type)}`
  const res = await api.post<Entity>(path, entity)
  warnIfMissingActions(res, path)
  return res
}

// dryRunCreateEntity evaluates field/option/relation affordances and
// soft validation against a candidate WITHOUT persisting (TKT-3I5U).
// The create form calls it on mount and (debounced) as the user types
// to gate inputs and surface warnings before commit. The verdicts are
// ADVISORY — the real createEntity re-authorizes. `signal` lets the
// caller drop a stale in-flight request (RR-ZKL2).
//
// Relations are intentionally NOT sent: a candidate has no real ID so
// edges can't be staged; relation affordances reflect the per-type
// verdict only.
export async function dryRunCreateEntity(
  type: string,
  candidate: Pick<CreateEntity, 'id' | 'prefix' | 'world' | 'properties' | 'content'>,
  signal?: AbortSignal
): Promise<Entity> {
  const path = `/${getPlural(type)}?dry_run=true`
  return api.post<Entity>(path, candidate, { signal })
}

// EntityPatch is the body shape for the unified PATCH endpoint.
// `relations` uses the JSON:API §9 wrapper exclusively; the legacy
// IDs-only form was removed in chore/drop-legacy-relations-shape.
//
// `properties_unset` (TKT-E6094) lets callers express "user cleared
// this field" distinct from "field was untouched". Autosave uses it
// to delete keys atomically alongside property upserts.
export type EntityPatch = Omit<Partial<Entity>, 'relations'> & {
  properties_unset?: string[]
  relations?: ModernRelationsField
  preconditions?: Preconditions
  // Row operations per rows property (TKT-U0M2FS1), applied to the stored value.
  rows?: Record<string, RowOp[]>
}

export async function updateEntity(
  type: string,
  id: string,
  patch: EntityPatch,
  etag?: string,
  signal?: AbortSignal
): Promise<Entity> {
  const path = `/${getPlural(type)}/${id}`
  const res = await api.patch<Entity>(path, patch, etag, signal)
  warnIfMissingActions(res, path)
  return res
}

export async function deleteEntity(type: string, id: string): Promise<void> {
  return api.delete(`/${getPlural(type)}/${id}`)
}

/**
 * Restores an entity that a DELETE marked as deleted. The server keeps a
 * marked entity for a short grace period before removing it for real; after
 * that, or on a server without soft delete, this rejects with a 404.
 */
export async function restoreEntity(type: string, id: string): Promise<void> {
  return api.post(`/${getPlural(type)}/${id}/restore`)
}

/**
 * Searches entities by query text, optionally filtered by type.
 * Pass an AbortSignal to cancel an in-flight request — the command palette
 * uses this to abort superseded searches as the user types.
 *
 * `world` selects the world the hits are resolved in. Omitted, the server
 * applies `app.default_world`; callers on a page pass `useWorld().worldParam`
 * so search agrees with the page the user is browsing.
 *
 * `link` names the relation a picker is about to create with each hit as its
 * source. The server then answers per row, in `linkable`, whether the
 * principal may create that edge.
 */
export async function searchEntities(
  query: string,
  opts: SearchOptions = {}
): Promise<ListResponse<Entity>> {
  const params: Record<string, string> = { q: query }
  if (opts.type) {
    params.type = opts.type
  }
  if (opts.world) {
    params.world = opts.world
  }
  if (opts.link) {
    params.relation = opts.link.relation
    params.direction = opts.link.direction
  }
  if (opts.limit) {
    params.limit = String(opts.limit)
  }
  if (opts.page && opts.page > 1) {
    params.page = String(opts.page)
  }
  return api.get<ListResponse<Entity>>('/_search', params, opts.signal)
}

// searchAllEntities pages: a runaway guard, as MAX_LIST_ALL_PAGES is. At
// the server's 1000-row page without a limit that is 50,000 rows.
const MAX_SEARCH_ALL_PAGES = 50

/**
 * Reads EVERY page of a search and merges them into one ListResponse. One
 * `/_search` read returns at most one page (1000 rows without a `limit`);
 * a caller that computes over the whole result, such as a dashboard
 * breakdown, follows `meta.has_more` through this helper instead of
 * treating the first page as the set.
 *
 * The contract is listAllEntities': response-driven paging, rows deduped
 * by id, a page cap after which the merged meta keeps has_more true, and
 * the signal aborts between pages. Pages are offsets into a live result: a
 * row created between pages can repeat (the dedupe drops it), and a row
 * deleted between pages can make one later row skip a page and be missed.
 * Free text pages only within its 1000 best hits.
 */
export async function searchAllEntities(
  query: string,
  opts: Omit<SearchOptions, 'page'> = {}
): Promise<ListResponse<Entity>> {
  const byId = new Map<string, Entity>()
  let res: ListResponse<Entity>
  let page = 1
  for (let fetched = 1; ; fetched++) {
    res = await searchEntities(query, { ...opts, page })
    for (const e of res.data) byId.set(e.id, e)
    if (!res.meta.has_more || fetched >= MAX_SEARCH_ALL_PAGES || res.data.length === 0) break
    page = res.meta.page + 1
  }
  const data = [...byId.values()]
  return {
    data,
    meta: { total: res.meta.total, page: 1, per_page: data.length, has_more: res.meta.has_more },
  }
}

/** Optional inputs of {@link searchEntities}. */
export interface SearchOptions {
  /** Only this entity type. */
  type?: string
  signal?: AbortSignal
  world?: string
  link?: SearchLinkContext
  /**
   * At most this many rows (1 to 100). Send it only when the caller shows
   * the server's first rows as they are: a caller that filters or re-ranks
   * the rows itself needs the full set. Without it the server ranks and returns
   * up to 1000 rows, which costs more database time and a larger response.
   */
  limit?: number
  /**
   * Which page of `limit` rows (1000 without a limit) to read; 1 when
   * omitted. `meta.has_more` says whether a later page holds rows; a caller
   * that needs every row uses searchAllEntities.
   */
  page?: number
}

/**
 * The relation context of a search: the hits are candidate SOURCES of an
 * incoming `relation` edge. The server accepts only `incoming`.
 */
interface SearchLinkContext {
  relation: string
  direction: 'incoming'
}

/**
 * The most recently modified entities of the given types, newest first.
 *
 * Uses the search query language (`type:` plus `sort:modified:desc`) with the
 * endpoint's `limit`, so only `limit` rows cross the wire. The server applies
 * the read gate before the limit. Type names come from the schema, never from
 * user input. `world` is as for `searchEntities`.
 */
export async function listRecentlyModified(
  types: string[],
  limit: number,
  signal?: AbortSignal,
  world?: string
): Promise<ListResponse<Entity>> {
  const params: Record<string, string> = {
    q: `type:${types.join(',')} sort:modified:desc`,
    limit: String(limit),
  }
  if (world) {
    params.world = world
  }
  return api.get<ListResponse<Entity>>('/_search', params, signal)
}

/**
 * ScopeDescriptor encodes the query that defines an ordered result set the
 * user is navigating — a typed list or a search result today. It is sent to
 * `/_position` as a single URL-encoded JSON `scope` param. `filters` uses the
 * same flat bracket-format keys as filterStateToApiParams ("filter[status]")
 * so the wire format has one source of truth. See backend internal/httpapi/
 * scope.go and issue #844.
 *
 * The list fields (sort, q, query_scope, the page tab, list_id) come from
 * ListQueryScope. `q` is required for a search scope and optional within a
 * list scope. Omitting `query_scope` resolves the position against the entity
 * type's DEFAULT scope: on a list showing `archief`, the open entity is then
 * absent from its own scope and the endpoint answers 404. The page tab fields
 * and `list_id` go only with source 'list'.
 */
export interface ScopeDescriptor extends ListQueryScope {
  // 'pile' walks one of the principal's piles (TKT-K3RJLH): it carries `pile`
  // and no other field, and the server refuses any other one.
  source: 'list' | 'search' | 'pile'
  // The pile id, for a pile scope only.
  pile?: string
  // Required for a list scope (single-type). Optional for a search scope,
  // where it narrows a possibly-mixed-type result to one type; omit it to
  // navigate across all matched types. The backend enforces this per-source.
  type?: string
  filters?: Record<string, string>
}

/** A neighbouring entity in a scope. `type` is needed to build the target's
 * detail route, since a search scope can span entity types. */
export interface PositionRef {
  id: string
  type: string
  /**
   * `ID` or `ID@face`: the row the scope holds. A pile holds a face, so its
   * prev/next links address it rather than the bare id. Absent from an older
   * server.
   */
  address?: string
}

/** EntityPosition mirrors the backend V1Position payload. */
export interface EntityPosition {
  prev: PositionRef | null
  next: PositionRef | null
  current: number
  total: number
}

/**
 * Resolve an entity's position within a scope. The server runs the same
 * filter/sort pipeline as the list endpoint and returns only {prev, next,
 * current, total} — no entity bodies — so navigation is correct at any set
 * size. Replaces the old per_page=1000 fetch-and-scan that silently truncated
 * past the pagination cap (#844).
 *
 * `world` is the page's world (`worldParam`), so the position is computed over
 * the set the page showed: a pile's total then equals its panel count.
 */
export async function getEntityPosition(
  id: string,
  scope: ScopeDescriptor,
  world?: string,
  signal?: AbortSignal
): Promise<EntityPosition> {
  const params: Record<string, string> = { id, scope: JSON.stringify(scope) }
  if (world) params.world = world
  return api.get<EntityPosition>('/_position', params, signal)
}

export async function analyze(): Promise<AnalyzeResult> {
  return api.get<AnalyzeResult>('/_analyze')
}

export async function getTemplates(entityType: string): Promise<Template[]> {
  return api.get<Template[]>(`/_templates/${entityType}`)
}

export async function createRelation(
  type: string,
  entityId: string,
  relationName: string,
  targetId: string,
  meta?: Record<string, unknown>,
  direction?: string
): Promise<void> {
  const body: { id: string; meta?: Record<string, unknown>; direction?: string } = { id: targetId }
  if (meta && Object.keys(meta).length > 0) {
    body.meta = meta
  }
  if (direction === 'incoming') {
    body.direction = direction
  }
  return api.post(`/${getPlural(type)}/${entityId}/relations/${relationName}`, body)
}

/**
 * Every visible relation of an entity, both directions, grouped by wire key.
 *
 * Incoming edges are keyed by the relation's INVERSE name, not its canonical
 * one, and each entry carries its own `direction`. The create body accepts
 * those same inverse keys (`resolveDirection` server-side), so a caller
 * building a create payload passes keys through unchanged rather than mapping
 * them back.
 *
 * Every edge whose peer the caller may not read is already dropped server-side,
 * so a derived count is a total over VISIBLE peers — per-principal by
 * construction, and deliberately not the raw graph total.
 */
export async function getAllEntityRelations(
  type: string,
  entityId: string
): Promise<Record<string, RelationEntry[]>> {
  // `entityId` is the ADDRESS (`POL-1@draft`), never a bare id plus a world:
  // a content-scoped relation belongs to one face, and this sub-resource
  // refuses `?world=` (422), so the face must ride the path.
  return api.get<Record<string, RelationEntry[]>>(`/${getPlural(type)}/${entityId}/relations`)
}

export async function getEntityRelations(
  type: string,
  entityId: string,
  relationName: string,
  direction?: string
): Promise<RelationEntry[]> {
  const params = direction === 'incoming' ? { direction } : undefined
  return api.get<RelationEntry[]>(
    `/${getPlural(type)}/${entityId}/relations/${relationName}`,
    params
  )
}

export async function updateRelationProperties(
  type: string,
  entityId: string,
  relationName: string,
  targetId: string,
  meta: Record<string, unknown>,
  direction?: string
): Promise<void> {
  return api.patch(`/${getPlural(type)}/${entityId}/relations/${relationName}/${targetId}`, {
    meta,
    ...(direction === 'incoming' ? { direction } : {}),
  })
}

/**
 * Moves the edge between `entityId` and `targetId` to another place among
 * the entity's edges of `relationName`: its outgoing edges, or with
 * `direction` 'incoming' the edges into it, where `targetId` and the
 * position name sources by address. The server answers 204; a reader that
 * wants the new order refetches the list.
 */
export async function moveRelation(
  type: string,
  entityId: string,
  relationName: string,
  targetId: string,
  position: RelationPosition,
  direction?: string
): Promise<void> {
  return api.patch(`/${getPlural(type)}/${entityId}/relations/${relationName}/${targetId}`, {
    position,
    ...(direction === 'incoming' ? { direction } : {}),
  })
}

/**
 * Moves row `id` of a manual list next to a neighbour in the reader's own
 * order (TKT-AVNEX5T). `params` are the params of the list read on screen,
 * so the server judges the move against the rows the reader sees.
 */
export async function moveListRow(
  params: ListParams,
  id: string,
  position: { before: string } | { after: string }
): Promise<void> {
  const query = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (key === 'page' || key === 'per_page' || value === undefined || value === '') continue
    query.set(key, String(value))
  }
  return api.post(`/_list_order?${query.toString()}`, { id, ...position })
}

export async function deleteRelation(
  type: string,
  entityId: string,
  relationName: string,
  targetId: string,
  direction?: string
): Promise<void> {
  const query = direction === 'incoming' ? `?direction=${direction}` : ''
  return api.delete(`/${getPlural(type)}/${entityId}/relations/${relationName}/${targetId}${query}`)
}

/**
 * Fetch the single advisory suggestion to show now, or null when nothing is
 * owed. A null suggestion is the NORMAL, frequent answer for a well-configured
 * system — not an error, and not an empty state worth apologising for.
 *
 * `world` is the world the reader is BROWSING, and it supplies the display
 * world only: the server consults it against each source's `visible_worlds:`
 * allow list. It scopes no read — which world a source queries is
 * `source_world:`, operator config that a caller cannot reach past.
 */
export async function getNextAction(
  world?: string,
  request: NextActionRequest = {},
  signal?: AbortSignal
): Promise<NextActionResponse> {
  const params: Record<string, string> = {}
  if (world) params.world = world
  const { placement, current } = request
  if (placement) {
    params.surface = placement.kind
    if (placement.view) params.view = placement.view
    if (placement.entity) params.entity = placement.entity
  }
  if (current) {
    params.current_source = current.source
    if (current.entity_id) params.current_entity = current.entity_id
    if (current.variant) params.current_variant = current.variant
  }
  return api.get<NextActionResponse>(
    '/_next_action',
    Object.keys(params).length ? params : undefined,
    signal
  )
}

/**
 * The page a suggestion is for, and the suggestion already on screen.
 *
 * `placement` lets the server apply the operator's placement and resolve
 * context sources for the viewed entity. `current` keeps the suggestion on
 * screen across a navigation: without it, every page would re-pick, and the
 * impression the previous page reported would hide it.
 */
export interface NextActionRequest {
  placement?: NextActionPlacement
  current?: NextActionCurrent
}

/** The fields that identify a suggestion, as `current` echoes them. */
export type NextActionCurrent = Pick<NextActionSuggestion, 'source' | 'entity_id' | 'variant'>

/**
 * Record how the user answered a suggestion.
 *
 * `shown` is sent when the suggestion is actually displayed, which is what
 * starts its cooldown — the GET deliberately does not, so a prefetch or a
 * discarded response cannot silently consume the suggestion.
 */
export async function sendNextActionFeedback(body: {
  source: string
  entity_id?: string
  variant?: string
  kind: NextActionFeedbackKind
  duration?: string
}): Promise<void> {
  await api.post('/_next_action', body)
}
