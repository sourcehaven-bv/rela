<script setup lang="ts">
import { ref, computed, watch, type Component } from 'vue'
import { accessRefusal } from '@/api/workspaceAccess'
import { RouterLink, useRoute, useRouter, type RouteLocationRaw } from 'vue-router'
import { useQuery, useMutation, useQueryCache } from '@pinia/colada'
import { useEntitiesStore, useSchemaStore, useUIStore } from '@/stores'
import { listAllEntities, getEntity, getErrorMessage } from '@/api'
import { entityKeys } from '@/queries/entities'
import { liveListPath } from '@/api/live'
import { useLiveSubscription } from '@/composables/useLiveSubscription'
import { beginOptimistic, rollbackOptimistic, settleOptimistic } from '@/queries/optimisticList'
import type {
  ActionConfig,
  CreateEntity,
  Entity,
  KanbanConfig,
  KanbanCardField,
  KanbanColumn,
  KanbanSwimlane,
  ListParams,
  PageScope,
} from '@/types'
import { viewHeaderMarkdown, viewFooterMarkdown } from '@/types'
import type { FilterState } from '@/types/filters'
import FilterBar from '@/components/lists/FilterBar.vue'
import SearchBox from '@/components/lists/SearchBox.vue'
import SortMenu, { type SortOption } from '@/components/lists/SortMenu.vue'
import { useListKeyboard } from '@/composables/useListKeyboard'
import { sortParam } from '@/utils/listParams'
import { useUrlSort } from '@/composables/useUrlSort'
import BackButton from '@/components/common/BackButton.vue'
import PageHeaderContent from '@/components/common/PageHeaderContent'
import EntityDetailPanel from '@/components/entity/EntityDetailPanel.vue'
import { useDetailPanel } from '@/composables/useDetailPanel'
import { useCreateModal } from '@/composables/useCreateModal'
import { usePageTabScope } from '@/composables/usePageTabScope'
import { useRelationColumns, OTHER_COLUMN } from '@/composables/useRelationColumns'
import { useBoardFlip } from '@/composables/useBoardFlip'
import { useWallGrouping } from '@/composables/useWallGrouping'
import { useListReorder } from '@/composables/useListReorder'
import { useKanbanCollapse } from '@/composables/useKanbanCollapse'
import { useBatchAction, isBatchAction } from '@/composables/useBatchAction'
import LLMBatchProposalDialog from '@/components/entity/LLMBatchProposalDialog.vue'
import InlineCreateFormModal from '@/components/forms/InlineCreateFormModal.vue'
import KanbanQuickAdd from '@/components/kanban/KanbanQuickAdd.vue'
import KanbanAddColumn from '@/components/kanban/KanbanAddColumn.vue'
import type { AddColumnTarget } from '@/configure/addEnumColumn'
import { useMe } from '@/queries/me'
import { useBackTarget } from '@/composables/useBackTarget'
import { useUrlFilterSync } from '@/composables/useUrlFilterSync'
import { useWorld } from '@/composables/useWorld'
import { actionAllowed } from '@/utils/affordancesWarning'
import { filterStateToApiParams } from '@/utils/filters'
import { entityRef } from '@/utils/entityRef'
import { toBusyEntries } from '@/utils/busy'
import { resolveUserToken } from '@/utils/userToken'
import { useUserToken } from '@/composables/useUserToken'
import { editFormRoute } from '@/utils/entityRoute'
import { fromPageQuery } from '@/utils/pageContext'
import { worldText } from '@/utils/worldText'
import { entityDisplayTitle } from '@/utils/entityDisplay'
import { renderMarkdown } from '@/utils/markdown'
import { hasIcon, resolveIcon } from '@/utils/icons'
import { formatCellValue } from '@/utils/format'
import { formatSummary } from '@/utils/summary'
import { styleStatusColor } from '@/utils/styleColors'
import { cellTone } from '@/utils/kanbanCellTone'
import { densePropertyRoutingHint } from '@/widgets/viewRouting'
import CardFieldList, { type ResolvedCardField } from '@/components/common/CardFieldList.vue'
import { useRelatedCardValues } from '@/composables/useRelatedCardValues'
import WorldBadge from '@/components/ui/WorldBadge.vue'
import LeaseBadge from '@/components/common/LeaseBadge.vue'
import { defaultRegistry } from '@/widgets/registry'
import type { DenseRoutingHint } from '@/widgets/viewRouting'
import RlButton from 'rela-components/components/common/RlButton.vue'
import RlBoard from 'rela-components/components/board/RlBoard.vue'
import RlSwimlaneBoard from 'rela-components/components/board/RlSwimlaneBoard.vue'
import type { DotColor, Section, Swimlane } from 'rela-components/types'
import type {
  BoardDropPosition,
  BoardSectionDropPosition,
} from 'rela-components/composables/useBoardDnd'
import RlStatusRegion from 'rela-components/components/feedback/RlStatusRegion.vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{
  id: string
  /** Set when the board is a tab of an entity page: cards are those the anchor reaches. */
  pageScope?: PageScope
}>()

const router = useRouter()
const route = useRoute()
const schemaStore = useSchemaStore()
const uiStore = useUIStore()
const { t } = useI18n()
const queryCache = useQueryCache()

// Back affordance — renders when ?return_to= or ?from= is present.
const backTarget = useBackTarget()

// State

// The selected world (`?world=`). A board is a projection through a world
// exactly as a list is: it decides which face each card shows AND which
// entities are on the board at all, since an entity with no face in the world
// is omitted entirely.
//
// `worldParam` is undefined under the default world, so it spreads into the
// params object without emitting an empty `?world=` — and it is part of the
// CACHE KEY below for the same reason EntityList keys on its params: two
// worlds are two different boards, and serving one from the other's cache
// would show faces the reader did not ask for.
const { world, isWorldBound, worldParam } = useWorld()

// The operator's announcement for the world on screen, or '' to announce
// nothing — the same split the list and detail pages make. Config, not data.
const worldBanner = computed<string>(
  () => (world.value ? schemaStore.worlds.get(world.value)?.banner : '') || ''
)

// Affordance gates: `_actions` map from the server. `false` → hide;
// anything else → render. Helper keeps the contract DRY across
// components; see frontend/src/utils/affordancesWarning.ts.
//
// From `_actions` alone, under every world. The server computes the map for
// the FACE each card shows, and the drag writes to that card's ADDRESS
// (`entityRef`) rather than its bare id, so a card that accepts the gesture
// writes the row the reader is looking at. A stand-in face the principal may
// not write reports `update: false` and refuses the drag up front — the
// honest ordering for a write triggered by a gesture. An earlier revision
// ANDed in `!isWorldBound`, which made every board read-only under a
// configured `default_world` (atlas worlds issue 2).
function canCreate(): boolean {
  return actionAllowed({ _actions: collectionActions.value }, 'create')
}
function canUpdate(entity: Entity): boolean {
  return actionAllowed(entity, 'update')
}

// The world note is a fact about a FACED type only: an entity of a type
// without faces has one state, present in every world, so no card can be
// missing from the board on the world's account (atlas worlds issue 1).
const boardTypeHasFaces = computed(() => {
  const def = schemaStore.getEntityType(kanbanConfig.value?.entity ?? '')
  return Object.keys(def?.faces ?? {}).length > 0
})
// The operator's `messages.projection` for the world, or nothing.
const projectionNote = computed<string>(() => {
  if (!boardTypeHasFaces.value) return ''
  const info = world.value ? schemaStore.worlds.get(world.value) : undefined
  return worldText(info?.messages?.projection, { world: schemaStore.worldLabel(world.value) })
})

// Computed
const kanbanConfig = computed(() => schemaStore.getKanban(props.id) as KanbanConfig | undefined)
// The search box names the type by its plural label, or leaves it out.
const searchPlaceholder = computed(() => {
  const plural = schemaStore.pluralLabel(kanbanConfig.value?.entity ?? '')
  return plural ? t('list.searchEntities', { entity: plural }) : t('list.searchPlaceholder')
})

// The board's filter controls are the list's: the same FilterBar, the same
// URL sync, and the same server-side `filter[...]` params, so a relation
// control (whose options are the relation's targets) works on a board exactly
// as on a list. The board used to filter client-side on
// `entity.properties[control.property]`, which silently ignored every
// `relation:` control. Properties pinned by the board's static `filters:`
// cannot be overridden from the URL, as on a list. Declared after
// kanbanConfig: useUrlFilterSync reads staticFilterProperties during setup.
const { filters, q: searchQuery, writeToQuery } = useUrlFilterSync({
  staticFilterProperties: () => new Set((kanbanConfig.value?.filters ?? []).map((f) => f.property)),
})

// The reader's sort, from the Sort menu, kept in `?sort=` like the search in
// `?q=`. The server orders the cards, so a column lists its cards in this
// order; no sort leaves the server default. This view is reused across
// boards, and another board's sort names properties of another entity, so a
// key the board cannot sort on is left out.
const sortSpecs = useUrlSort(() => new Set(sortOptions.value.map((o) => o.property)))

// Every sortable property of the board's entity: a board has no column
// headers to derive the choice from, and a card shows only some of them.
// Read from the schema store, not `entityType`, which is declared further
// down: the board's read depends on the sort and runs before that line.
const sortOptions = computed<SortOption[]>(() =>
  Object.entries(schemaStore.getEntityType(kanbanConfig.value?.entity ?? '')?.properties ?? {})
    .filter(([, def]) => !def.list && def.type !== 'file')
    .map(([property]) => ({ property, label: property }))
)

const searchBoxRef = ref<InstanceType<typeof SearchBox> | null>(null)
const filterBarRef = ref<InstanceType<typeof FilterBar> | null>(null)

function handleSearchUpdate(value: string) {
  writeToQuery(filters.value, value)
}

// `/` focuses the search box and `f` opens the filters, as on a list. The
// board has no row cursor, so it takes only these two keys.
useListKeyboard({
  itemCount: ref(0),
  onFocusSearch: () => searchBoxRef.value?.focus(),
  onOpenFilter: () => filterBarRef.value?.open(),
})

// Cards may render relation targets by ID; when any card field references a
// relation we must ask the server to embed the related entities (?include=*)
// so we can resolve those IDs to titles, or read a property of the related
// entities (TKT-8Z2LT3). Property-only boards fetch without includes, exactly
// as before.
// A `display: count` relation field needs no titles: it counts the ids the
// `relations` map already carries.
const hasRelationFields = computed(
  () =>
    !!kanbanConfig.value?.columns_from ||
    (kanbanConfig.value?.card.fields?.some((f) => !!f.relation && f.display !== 'count') ?? false)
)
const hasCommentCounts = computed(
  () => kanbanConfig.value?.card.fields?.some((f) => f.comments) ?? false
)
// The channel type a busy card field shows, from the first field that names
// one. Validation allows at most one per card.
const busyType = computed(() => kanbanConfig.value?.card.fields?.find((f) => f.busy)?.busy)

// A relation-backed board (`columns_from`) takes its columns from the
// targets of a single-valued relation instead of an enum (TKT-KJ3Q07).
const columnsFrom = computed(() => kanbanConfig.value?.columns_from)
const relationColumns = useRelationColumns(
  columnsFrom,
  computed(() => props.pageScope),
  computed(() => worldParam.value)
)

// A wall (`layout: wall`, TKT-0VBQW0H) lays the cards out as a wrapping grid.
// Without columns it is one grid of every card (a plain wall); with
// `columns_from` the loose cards are a pile on top, the targets are groups
// below, and a card dropped on a loose card makes a new group.
const isWall = computed(() => kanbanConfig.value?.layout === 'wall')
const isPlainWall = computed(
  () => isWall.value && !columnsFrom.value && !kanbanConfig.value?.column_property
)
const isGrouping = computed(() => isWall.value && !!columnsFrom.value)
const isNotes = computed(() => kanbanConfig.value?.card.style === 'note')

// A tab of an entity page narrows the board to the anchor's cards.
const tabScope = usePageTabScope(() => props.pageScope)

// The board's list query (FEAT-XY2D1L). The key derives from the
// configured entity type, so switching boards (props.id) switches cache
// entries automatically, and useEvents' targeted SSE invalidation on
// ['entities', <type>] marks it stale and triggers a *background*
// refetch while this view is mounted. The template gates its spinner on
// `isPending` (no data yet), so refetches — including echoes of this
// client's own writes — never blank the board.
// listAllEntities, not listEntities: the board partitions the COMPLETE
// set by column property, and a single list call is one page (default
// 25) — treating it as the full set silently dropped page 2+ from the
// board (BUG-5OAQUG).
const boardParams = computed<ListParams | undefined>(() => {
  const params: ListParams = {}
  // The board's `condition:` is applied by the server, as a list's is.
  if (kanbanConfig.value?.condition) params.kanban_id = props.id
  if (hasRelationFields.value) params.include = '*'
  if (hasCommentCounts.value) params.comment_counts = true
  if (busyType.value) params.busy = busyType.value
  if (worldParam.value) params.world = worldParam.value
  // See the same attachment in EntityList: the board's configured scope has to
  // travel on the request, since the endpoint is keyed by type.
  if (kanbanConfig.value?.query_scope) params.query_scope = kanbanConfig.value.query_scope
  // The user's filter controls, serialized exactly as EntityList does. They
  // are part of the params, so each filter state is its own cache entry.
  Object.assign(params, filterStateToApiParams(filters.value))
  if (searchQuery.value) params.q = searchQuery.value
  if (sortSpecs.value.length) params.sort = sortParam(sortSpecs.value)
  Object.assign(params, tabScope.params.value)
  return Object.keys(params).length ? params : undefined
})

// The board whose data the query last resolved; see placeholderData below.
let heldBoardId: string | undefined

const boardQuery = useQuery({
  // listParams, not the param-free `list`: the world has to separate cache
  // entries. It still shares the `list(type)` prefix, so SSE invalidation
  // reaches every world's board in one go.
  key: () => entityKeys.listParams(kanbanConfig.value?.entity ?? '', boardParams.value),
  // The signal matters more here than on single-fetch queries: when a
  // refetch supersedes this call (drag-drop settle, SSE echo), it also
  // cancels the remaining page fetches of the superseded loop.
  query: async ({ signal }) => {
    const config = kanbanConfig.value
    if (!config) throw new Error(`unknown kanban view: ${props.id}`)
    const boardId = props.id
    const result = await listAllEntities(config.entity, boardParams.value, signal)
    heldBoardId = boardId
    return result
  },
  enabled: () => !!kanbanConfig.value,
  // A filter change is a new key, which would start out pending and blank the
  // board while every page reloads. Hold the previous cards instead, as
  // EntityList does — but only for the same board: this view is reused across
  // boards, and another board's cards must not appear under this one's columns.
  placeholderData: (prev) => (heldBoardId === props.id ? prev : undefined),
})

// Live view (TKT-HJ5Z9Y). A board reads every page, but a subscription names
// one GET, so it watches the first 100 cards, as a grouped list does. That
// is what carries a claim or release (`_lease`), which changes no entity and
// so sends no `entity:changed`; cards past the first 100 still refresh on
// entity changes.
//
// Opening a board therefore loads it twice. The query loads it once; then,
// when the server accepts the subscription PUT, useLiveSubscription runs the
// invalidate below once as the baseline refetch, and every page loads again.
// The double load is accepted. The server takes its baseline when it accepts
// the PUT, and the API contract asks the client to refetch at that moment: a
// claim landing between the board's own fetch and the baseline would
// otherwise never show.
useLiveSubscription(
  'kanban-board',
  () => {
    const config = kanbanConfig.value
    if (!config) return null
    return liveListPath(config.entity, { ...boardParams.value, page: 1, per_page: 100 })
  },
  () =>
    void queryCache.invalidateQueries({
      key: entityKeys.listParams(kanbanConfig.value?.entity ?? '', boardParams.value),
      exact: true,
    })
)

const entities = computed(() => boardQuery.data.value?.data ?? [])
const includedEntities = computed<Record<string, Entity>>(
  () => boardQuery.data.value?.included ?? {}
)
const collectionActions = computed(() => boardQuery.data.value?._actions)
const loading = computed(() => boardQuery.isPending.value)

// has_more on the MERGED response means listAllEntities hit its page cap
// — the one case where the board is knowingly incomplete. Should never
// occur in practice (~5,000 entities), but silent truncation is exactly
// this view's bug class, so it gets a visible banner, not a console line.
const truncated = computed(() => boardQuery.data.value?.meta.has_more === true)
const totalCount = computed(() => boardQuery.data.value?.meta.total ?? 0)
const loadError = computed(() => {
  const err = boardQuery.error.value
  if (!err) return null
  return getErrorMessage(err, t('kanban.loadFailed'))
})

// pageState mirrors DynamicForm's `form-state-*` contract: a stable signal
// that this screen has finished resolving, so a screenshot{} capture can wait
// for it rather than hanging until its timeout.
const pageState = computed<'pending' | 'loaded' | 'error'>(() => {
  if (loadError.value) return 'error'
  return loading.value ? 'pending' : 'loaded'
})

// Admin-authored info regions from data-entry.yaml, rendered as sanitized
// markdown (renderMarkdown) above and below the board. Shares its resolvers and
// its .view-info styles with EntityList so both views behave identically.
const headerHtml = computed(() => renderMarkdown(viewHeaderMarkdown(kanbanConfig.value)))
const footerHtml = computed(() => renderMarkdown(viewFooterMarkdown(kanbanConfig.value)))

const entityType = computed(() => {
  if (!kanbanConfig.value) return undefined
  return schemaStore.getEntityType(kanbanConfig.value.entity)
})

// The one column of a plain wall.
const WALL_COLUMN = '__wall__'

const columns = computed(() => {
  if (!kanbanConfig.value) return []

  // Relation-backed: the targets, then an Other column for cards whose
  // target is not offered here, shown only when a card lands in it.
  if (columnsFrom.value) {
    const cols: KanbanColumn[] = relationColumns.columns.value.map((c) => ({
      value: c.value,
      label: c.label,
    }))
    const hasOther = entities.value.some((e) => relationColumns.columnOf(e) === OTHER_COLUMN)
    // On a wall, Other is the pile and always shows, as the place new cards
    // land and ungrouped cards go back to.
    if (hasOther || isWall.value) cols.push({ value: OTHER_COLUMN, label: t('kanban.otherColumn') })
    return cols
  }

  if (isPlainWall.value) {
    return [
      { value: WALL_COLUMN, label: kanbanConfig.value.title ?? t('kanban.boardLabelDefault') },
    ]
  }

  // Use defined columns or generate from unique values
  if (kanbanConfig.value.columns?.length) {
    return kanbanConfig.value.columns
  }

  // Default to the property's DECLARED enum values, in declaration order.
  //
  // `column_property` is required to be an enum (validate.go rejects anything
  // else), so the correct, ordered list is known at config-load time. Deriving
  // it from the data instead produced a board that was a picture of the current
  // rows rather than of the workflow: a state nobody is currently in had no
  // column at all — so a card could not be dragged BACK to it — and the order
  // followed entity insertion, which put `done` left of `doing` (TKT-R7H6G1).
  const property = kanbanConfig.value.column_property
  const declared = schemaStore.enumValuesForProperty(property, kanbanConfig.value.entity)
  if (declared?.length) {
    return declared.map((v): KanbanColumn => ({
      value: v,
      label: schemaStore.getEnumLabel(v, property, kanbanConfig.value?.entity) ?? v,
    }))
  }

  // Last resort for a non-enum property. The server rejects that today, so
  // this is unreachable in a valid config — kept so a schema that somehow
  // slips through renders a board instead of nothing.
  const values = new Set<string>()
  for (const entity of entities.value) {
    const val = String(entity.properties[property] || '')
    if (val) values.add(val)
  }
  return Array.from(values).map((v): KanbanColumn => ({ value: v, label: v }))
})

const signedInUser = useUserToken(() => (kanbanConfig.value?.filters ?? []).map((f) => f.value))

const filteredEntities = computed(() => {
  let result = [...entities.value]

  // Apply kanban config filters. A `$user` value is the signed-in user;
  // until /_me names one, it matches no card.
  if (kanbanConfig.value?.filters) {
    for (const filter of kanbanConfig.value.filters) {
      const target = resolveUserToken(filter.value, signedInUser.value)
      result = result.filter((entity) => {
        if (target === undefined) return false
        const val = String(entity.properties[filter.property] || '')
        switch (filter.operator) {
          case '=':
          case '==':
            return val === target
          case '!=':
            return val !== target
          default:
            return true
        }
      })
    }
  }

  return result
})

// Swimlanes (rows in 2D grid layout)
const swimlanes = computed(() => {
  if (!kanbanConfig.value?.swimlane_property) return []

  // Use defined swimlanes or generate from unique values
  if (kanbanConfig.value.swimlanes?.length) {
    return kanbanConfig.value.swimlanes
  }

  // Same rule as the columns above: prefer the declared enum order. The old
  // path sorted alphabetically, which is just as arbitrary for a workflow as
  // insertion order — and equally hid a swimlane nobody currently occupies.
  const property = kanbanConfig.value.swimlane_property
  const declared = schemaStore.enumValuesForProperty(property, kanbanConfig.value.entity)
  if (declared?.length) {
    return declared.map((v): KanbanSwimlane => ({
      value: v,
      label: schemaStore.getEnumLabel(v, property, kanbanConfig.value?.entity) ?? v,
    }))
  }

  // Unreachable for the same reason as the column fallback — swimlane_property
  // is enum-required too (validate.go) — but kept, and sorted, so a config that
  // slips through renders deterministically rather than not at all.
  const values = new Set<string>()
  for (const entity of entities.value) {
    const val = String(entity.properties[property] || '')
    if (val) values.add(val)
  }
  return Array.from(values)
    .sort()
    .map((v): KanbanSwimlane => ({ value: v, label: v }))
})

const hasSwimmlanes = computed(() => swimlanes.value.length > 0)

// Accessible name for the board region. The columns are sections inside it, so
// the group needs its own name to be distinguishable from the rest of the page.
const boardLabel = computed(() =>
  kanbanConfig.value?.title
    ? t('kanban.boardLabel', { title: kanbanConfig.value.title })
    : t('kanban.boardLabelDefault')
)

// Column header text. An explicit kanban-config column label wins; otherwise
// fall back to the enum's display label for the grouping value, then the raw
// value. Keeps headers consistent with the card badges (which resolve labels
// via Badge). `column.label` defaults to the value for auto-generated columns
// (see the columns computed), so treat label===value as "no explicit label".
function columnTitle(column: { value: string; label?: string }): string {
  if (columnsFrom.value) return column.label ?? column.value
  if (column.label && column.label !== column.value) return column.label
  const property = kanbanConfig.value?.column_property
  const entityTypeName = kanbanConfig.value?.entity
  return (
    schemaStore.getEnumLabel(column.value, property, entityTypeName) ?? column.label ?? column.value
  )
}

const entitiesByColumn = computed(() => {
  const grouped: Record<string, Entity[]> = {}
  const property = kanbanConfig.value?.column_property || ''

  for (const column of columns.value) {
    grouped[column.value] = []
  }

  for (const entity of filteredEntities.value) {
    const val = columnsFrom.value
      ? relationColumns.columnOf(entity)
      : isPlainWall.value
        ? WALL_COLUMN
        : String(entity.properties[property] || '')
    if (grouped[val]) {
      grouped[val].push(entity)
    }
  }

  return grouped
})

// 2D grouping for swimlane mode: entitiesByCell[column][swimlane] = entities
const entitiesByCell = computed(() => {
  if (!hasSwimmlanes.value) return {}

  const cells: Record<string, Record<string, Entity[]>> = {}
  const colProp = kanbanConfig.value?.column_property || ''
  const swimProp = kanbanConfig.value?.swimlane_property || ''

  // Initialize all cells
  for (const column of columns.value) {
    cells[column.value] = {}
    for (const swimlane of swimlanes.value) {
      cells[column.value][swimlane.value] = []
    }
  }

  // Group entities into cells
  for (const entity of filteredEntities.value) {
    const colVal = String(entity.properties[colProp] || '')
    const swimVal = String(entity.properties[swimProp] || '')
    if (cells[colVal] && cells[colVal][swimVal]) {
      cells[colVal][swimVal].push(entity)
    }
  }

  return cells
})

// A card as the library board holds it: the id and title it reads, and the
// entity our card slot renders.
interface BoardCard {
  id: string
  title: string
  entity: Entity
}

function toCard(entity: Entity): BoardCard {
  return { id: entity.id, title: getCardTitle(entity), entity }
}

function iconFor(name?: string) {
  return hasIcon(name) ? resolveIcon(name) : undefined
}

// A relation-backed column's colour, from its target's `style_from` value.
const relationColumnColors = computed(() => {
  const colors = new Map<string, DotColor>()
  for (const c of relationColumns.columns.value) if (c.color) colors.set(c.value, c.color)
  return colors
})

// An enum column's colour, from the app `styles:` entry for its value, the
// colour the value's badge shows. A value with no style has none.
const enumColumnStyles = computed(() => {
  const config = kanbanConfig.value
  if (!config || columnsFrom.value) return undefined
  return schemaStore.stylesForProperty(config.column_property, config.entity)
})

function columnColor(value: string): DotColor | undefined {
  if (columnsFrom.value) return relationColumnColors.value.get(value)
  return styleStatusColor(enumColumnStyles.value, value)
}

// The lines under each column heading for `column_summary:` (TKT-SVLQQ6),
// one per entry. Computed here because the board already holds every card,
// and only the cards the server served to this reader, so a summary shows
// nothing the cards do not. The server refuses the key on a swimlane board.
function columnSummary(items: Entity[]): string[] | undefined {
  const specs = kanbanConfig.value?.column_summary
  if (!specs?.length || hasSwimmlanes.value) return undefined
  return specs.map((spec) =>
    formatSummary(
      spec,
      items,
      spec.property ? entityType.value?.properties[spec.property] : undefined,
      uiStore.effectiveTimezone
    )
  )
}

// Folded columns, remembered per board. Only declared columns carry a config
// default; an inferred column starts open.
const columnCollapse = useKanbanCollapse(
  () => props.id,
  () =>
    Object.fromEntries(
      (kanbanConfig.value?.columns ?? []).map((c) => [c.value, c.collapsed ?? false])
    )
)

const boardSections = computed((): Section<BoardCard>[] =>
  columns.value.map((column) => {
    const items = entitiesByColumn.value[column.value] ?? []
    return {
      id: column.value,
      title: columnTitle(column),
      icon: iconFor(column.icon),
      color: columnColor(column.value),
      collapsed: columnCollapse.isCollapsed(column.value),
      summary: columnSummary(items),
      items: items.map(toCard),
    }
  })
)

// Batch `llm:` actions in the header (TKT-I2SRNWR). A button shows when the
// list response offers `action:<id>`; it runs on the cards in the open
// columns, after the board's filters.
const batchAction = useBatchAction()
const boardActions = computed(() =>
  (kanbanConfig.value?.actions ?? []).flatMap((id) => {
    const action = schemaStore.getAction(id)
    if (!action || !isBatchAction(action) || collectionActions.value?.[`action:${id}`] !== true) return []
    return [{ id, action }]
  })
)
function runBoardAction(id: string, action: ActionConfig) {
  const addresses = columns.value
    .filter((c) => !columnCollapse.isCollapsed(c.value))
    .flatMap((c) => (entitiesByColumn.value[c.value] ?? []).map((e) => entityRef(e)))
  void batchAction.start(id, action, kanbanConfig.value?.entity ?? '', addresses, (n, max) =>
    t('kanban.batchTooMany', { n, max })
  )
}

function sectionId(section: string | Section<BoardCard>): string {
  return typeof section === 'string' ? section : section.id
}

function collapseColumn(section: string | Section<BoardCard>) {
  columnCollapse.setCollapsed(sectionId(section), true)
}

function expandColumn(section: string | Section<BoardCard>) {
  columnCollapse.setCollapsed(sectionId(section), false)
}

// Lanes the user folded away. View state only, so it resets with the page.
const collapsedLanes = ref(new Set<string>())

const boardLanes = computed((): Swimlane<BoardCard>[] =>
  swimlanes.value.map((lane) => ({
    id: lane.value,
    title: lane.label || lane.value,
    icon: iconFor(lane.icon),
    collapsed: collapsedLanes.value.has(lane.value),
    sections: boardSections.value.map((column) => ({
      ...column,
      tone: cellTone(kanbanConfig.value?.cell_colors?.[column.id]?.[lane.value], toneLabels.value),
      items: (entitiesByCell.value[column.id]?.[lane.value] ?? []).map(toCard),
    })),
  }))
)

// The label a tone cell shows when the config gives none (TKT-83S9G0Z).
const toneLabels = computed(() => ({
  success: t('kanban.cellTone.success'),
  warning: t('kanban.cellTone.warning'),
  error: t('kanban.cellTone.error'),
  info: t('kanban.cellTone.info'),
  new: t('kanban.cellTone.new'),
}))

function toggleLane(lane: Swimlane<BoardCard>) {
  const next = new Set(collapsedLanes.value)
  if (!next.delete(lane.id)) next.add(lane.id)
  collapsedLanes.value = next
}

// Drag-drop write path: optimistic copy-on-write against the query
// cache, rollback + toast on failure, reconcile with server truth via
// invalidation on settle. Cached entities are never mutated in place —
// other subscribers may hold references to the same objects.
interface MoveCardVars {
  entity: Entity
  updates: Record<string, string>
  /** Relation-backed board: the card's single edge is re-pointed at `target`. */
  relation?: { name: string; target: { type: string; id: string } }
}

const entitiesStore = useEntitiesStore()

const { mutateAsync: moveCard } = useMutation({
  mutation: ({ entity, updates, relation }: MoveCardVars) => {
    const config = kanbanConfig.value
    if (!config) throw new Error(`unknown kanban view: ${props.id}`)
    // A full linkage (`data`) replaces the edge set in one PATCH, so the card
    // leaves its old column as it enters the new one.
    if (relation) return moveRelationCard(config.entity, entity, relation)
    // To the card's ADDRESS, face included — see utils/entityRef. Through the
    // entities store so the edit form, which reads its cache, sees the move
    // without waiting for the SSE invalidation.
    const pre = rowPreconditions(entity, updates)
    return entitiesStore.update(config.entity, entityRef(entity), {
      properties: updates,
      ...(Object.keys(pre).length ? { preconditions: { properties: pre } } : {}),
    })
  },
  onMutate({ entity, updates, relation }: MoveCardVars) {
    return beginOptimistic(
      queryCache,
      entityKeys.list(kanbanConfig.value?.entity ?? ''),
      entity.id,
      relation
        ? (e) => ({ ...e, relations: { ...e.relations, [relation.name]: [relation.target.id] } })
        : (e) => ({ ...e, properties: { ...e.properties, ...updates } })
    )
  },
  onError(err, _vars, context) {
    rollbackOptimistic(queryCache, context)
    console.error('Failed to update entity:', err)
    uiStore.error(getErrorMessage(err, t('kanban.moveFailed')))
  },
  async onSettled(_data, _err, _vars, context) {
    await settleOptimistic(queryCache, context)
  },
})

/**
 * moveRelationCard re-points the card's column edge. A list row has no
 * relations token, so it reads the card first, in the board's world: a stored
 * edge that differs from the one the board showed is refused as a conflict,
 * and the read's token guards the gap until the write. A move waits for the
 * card's previous move, whose optimistic edge the next read must already see.
 */
async function moveRelationCard(
  type: string,
  entity: Entity,
  relation: NonNullable<MoveCardVars['relation']>
): Promise<Entity> {
  const previous = pendingMoves.get(entity.id)
  const run = (previous ?? Promise.resolve())
    .catch(() => undefined)
    .then(() => writeRelationMove(type, entity, relation))
  pendingMoves.set(entity.id, run)
  try {
    return await run
  } finally {
    if (pendingMoves.get(entity.id) === run) pendingMoves.delete(entity.id)
  }
}

const pendingMoves = new Map<string, Promise<unknown>>()

async function writeRelationMove(
  type: string,
  entity: Entity,
  relation: NonNullable<MoveCardVars['relation']>
): Promise<Entity> {
  const ref = entityRef(entity)
  const current = await getEntity(type, ref, worldParam.value ? { world: worldParam.value } : undefined)
  if (!sameTargets(current.relations?.[relation.name], entity.relations?.[relation.name])) {
    throw new Error(t('kanban.moveConflict'))
  }
  const token = current._versions?.relations
  return entitiesStore.update(type, ref, {
    relations: { [relation.name]: { data: [relation.target] } },
    ...(token ? { preconditions: { relations: token } } : {}),
  })
}

function sameTargets(a: string[] | undefined, b: string[] | undefined): boolean {
  const x = [...(a ?? [])].sort()
  const y = [...(b ?? [])].sort()
  return x.length === y.length && x.every((id, i) => id === y[i])
}

/**
 * rowPreconditions names, per moved property, the token of the value the
 * board showed, so a move over another user's change gets a 412 instead of
 * overwriting it. A row without a token is sent unguarded.
 */
function rowPreconditions(entity: Entity, updates: Record<string, string>): Record<string, string> {
  const out: Record<string, string> = {}
  for (const prop of Object.keys(updates)) {
    const token = entity._versions?.properties?.[prop]
    if (token) out[prop] = token
  }
  return out
}

function getCardTitle(entity: Entity): string {
  if (!kanbanConfig.value) return entity.id
  return String(entity.properties[kanbanConfig.value.card.title] || entity.id)
}

// relationCardKey resolves the key under which a card field's relation
// targets are serialized on the entity's `relations` map. Outgoing edges
// are keyed by the relation name itself; incoming edges are keyed by the
// relation's declared inverse (schemaStore.getInverseName), falling back to
// `<relation>_inverse` when no inverse is declared. This mirrors the wire
// contract shared with EntityList relation columns (TKT-ODHV2D). The list
// endpoint serves incoming edges under that key, gated like outgoing ones.
function relationCardKey(field: KanbanCardField): string {
  const rel = field.relation || ''
  if (field.direction === 'incoming') {
    return schemaStore.getInverseName(rel) || `${rel}_inverse`
  }
  return rel
}

function getCardFieldValue(entity: Entity, field: KanbanCardField): string {
  if (field.relation && !field.property) {
    const ids = entity.relations?.[relationCardKey(field)] || []
    return ids
      .map((id) => {
        const included = includedEntities.value[id]
        // Unresolved target → raw ID fallback, matching EntityList.vue's
        // getFormattedCellValue (`included ? title : id`). Intentionally NOT
        // divergent: kanban and the list share one relation-cell contract
        // (RR-XM5ZEB). ACL-hidden targets do not leak their IDs here because
        // TKT-ODHV2D's server gate (`visibleRelationIDs`) removes hidden
        // neighbour IDs from the `relations` map before it reaches this
        // fallback — the SPA never sees a hidden ID to fall back to.
        return included ? entityDisplayTitle(included) : id
      })
      .join(', ')
  }
  if (!field.property) return ''
  // Formatted via the shared cell formatter so cards agree with list cells
  // (dates render human-readably, booleans as Yes/No, rrules as text). This
  // used to be a bare String(v || ''), which showed raw ISO datetimes and
  // "true" on cards -- see TKT-S9C14S.
  return formatCellValue(
    entity.properties[field.property],
    field.property,
    entityType.value,
    uiStore.effectiveTimezone
  )
}

// The count a count field shows, or undefined for any other field. A relation
// count is the number of ids in the gated `relations` map, so a neighbour the
// reader cannot see is never counted. A comment count is absent when the server
// did not serve one (no comment:read across the project), which renders as 0.
function cardFieldCount(entity: Entity, field: KanbanCardField): ResolvedCardField['count'] {
  if (field.comments) return { value: entity._comment_count ?? 0, icon: 'message-square' }
  if (field.relation && field.display === 'count') {
    return { value: new Set(entity.relations?.[relationCardKey(field)]).size, icon: 'git-branch' }
  }
  return undefined
}

// The stored property value, unformatted. PROPERTY fields only -- a relation
// field has no stored property and callers must use getCardFieldValue for it.
// (An earlier version returned the joined relation string from here, which
// made a function named "raw" hand pre-formatted text to a widget the moment
// anyone added a relation widget.)
function getCardFieldStoredValue(entity: Entity, field: KanbanCardField): unknown {
  if (!field.property) return undefined
  return entity.properties[field.property]
}

// Related-property fields (TKT-8Z2LT3): the property of each related entity,
// read from the gated include block. See useRelatedCardValues.
const { relatedCardValues } = useRelatedCardValues({
  fields: () => kanbanConfig.value?.card.fields ?? [],
  included: () => includedEntities.value,
  relationKey: relationCardKey,
})

// Widget resolution for property card-fields, computed once per configured
// field rather than per card (RR-UD2A). Relation fields are absent on
// purpose: they have no PropertyDef and no relation widget, so they keep the
// joined-titles string path.
const cardFieldWidgets = computed(() => {
  const byProperty = new Map<string, { component: Component; hint: DenseRoutingHint }>()
  const type = entityType.value
  if (!type) return byProperty
  for (const field of kanbanConfig.value?.card.fields ?? []) {
    if (!field.property || field.relation || byProperty.has(field.property)) continue
    const hint = densePropertyRoutingHint(type.properties[field.property], field.property)
    byProperty.set(field.property, { component: defaultRegistry.resolveDense(hint), hint })
  }
  return byProperty
})

// One resolved card field: the widget plus the value shaped the way it wants.
// undefined means render the plain string span (relation fields, or a
// property with no widget entry).
//
// Unlike EntityList this needs no empty-value guard: visibleCardFields has
// already dropped empty fields before the template renders, so a widget's
// "no value" placeholder (MultiSelectWidget's em-dash, RR-UD2C) is
// unreachable here.
/**
 * Every visible field for one card, resolved once.
 *
 * The template used to call `resolveCardField` three times per field per card
 * (once for `v-if`, once for the component, once for each bound prop), so a
 * board of 50 cards with 3 fields did 450 resolutions per render where 150
 * would do — and each one re-derives a value the widget map already holds.
 *
 * Empty fields are dropped here rather than in the renderer, keeping the
 * dense-surface rule (empty renders as nothing, not a placeholder) with the
 * code that knows how a value is formatted.
 */
function resolvedCardFields(entity: Entity): ResolvedCardField[] {
  const out: ResolvedCardField[] = []

  for (const field of kanbanConfig.value?.card.fields ?? []) {
    if (field.busy) {
      // Only the asked type: the server answers for the board's one type.
      const busy = toBusyEntries(entity._busy, field.busy)
      if (busy.length > 0) out.push({ field, text: '', busy })
      continue
    }
    const count = cardFieldCount(entity, field)
    if (count !== undefined) {
      // Zero renders nothing, like any empty card field.
      if (count.value > 0) out.push({ field, text: String(count.value), count })
      continue
    }
    if (field.relation && field.property) {
      const values = relatedCardValues(entity, field)
      if (values.length > 0) {
        out.push({ field, text: values.map((v) => v.text).join(', '), values })
      }
      continue
    }
    const text = getCardFieldValue(entity, field)
    if (text === '') continue

    // Relation fields have no PropertyDef and so no widget: they render as
    // joined target titles, the contract shared with list relation columns.
    const entry =
      field.property && !field.relation ? cardFieldWidgets.value.get(field.property) : undefined

    out.push({
      field,
      component: entry?.component,
      propertyName: entry?.hint.propertyName,
      modelValue: entry
        ? entry.hint.preformatted
          ? text
          : getCardFieldStoredValue(entity, field)
        : undefined,
      text,
    })
  }
  return out
}

function canMoveCard(card: BoardCard): boolean {
  return canUpdate(card.entity)
}

// On a board whose cards the reader may reorder, every card can be picked up:
// moving one within its column writes the anchor's edge, not the card.
function boardCanMove(card: BoardCard): boolean {
  // A plain wall has nothing to change on a card; a drag can only reorder.
  if (isPlainWall.value) return reorder.reorderable.value
  return reorder.reorderable.value || canMoveCard(card)
}

// Card order on a tab shown in relation order: the order the reader sets by
// dropping a card before or after another. One order runs through every
// column, so a card placed before another lands there whichever column it
// came from.
const reorder = useListReorder({
  order: () => boardQuery.data.value?.meta.relation_order,
  active: () => tabScope.relationOrdered.value,
  rows: () => entities.value,
  key: () => entityKeys.listParams(kanbanConfig.value?.entity ?? '', boardParams.value),
  type: () => kanbanConfig.value?.entity ?? '',
})

// The board reports a drop on another column (and lane), and with `reorder`
// the card it landed against. The move writes the values the card now sits
// under, then its place: in that order, so a failed column change leaves the
// card where it was rather than half moved.
async function onMove({
  item,
  to,
  lane,
  at,
}: {
  item: BoardCard
  to: Section<BoardCard>
  lane?: Swimlane<BoardCard>
  at?: BoardDropPosition
}) {
  const config = kanbanConfig.value
  const entity = item.entity
  if (!config) return
  flip.flash(entity.id)

  if (isPlainWall.value) {
    if (at && at.placement !== 'onto') await reorder.onReorder(rowMove(entity, at))
    return
  }

  if (config.columns_from) {
    const target = relationColumns.targetType.value
    if (!target) return
    if (at?.placement === 'onto') {
      if (!isGrouping.value) return
      if (canUpdate(entity)) await wall.groupOnto(entity, at.targetId)
      else uiStore.error(t('kanban.moveForbidden'))
      return
    }
    // Other names no target. On a wall it is the pile, and a drop there takes
    // the card out of its group; elsewhere it is where unoffered cards wait.
    if (to.id === OTHER_COLUMN && relationColumns.columnOf(entity) !== OTHER_COLUMN) {
      if (!isWall.value) return
      if (!canUpdate(entity)) {
        uiStore.error(t('kanban.moveForbidden'))
        return
      }
      await wall.ungroup(entity)
    } else if (relationColumns.columnOf(entity) !== to.id) {
      if (!canUpdate(entity)) {
        uiStore.error(t('kanban.moveForbidden'))
        return
      }
      try {
        await moveCard({
          entity,
          updates: {},
          relation: { name: config.columns_from.relation, target: { type: target, id: to.id } },
        })
      } catch {
        return // reported by the mutation
      }
    }
    if (at) await reorder.onReorder(rowMove(entity, at))
    return
  }

  const colProp = config.column_property
  const swimProp = config.swimlane_property

  // The values the card now sits under that differ from its own.
  const updates: Record<string, string> = {}
  if (String(entity.properties[colProp] || '') !== to.id) {
    updates[colProp] = to.id
  }
  if (swimProp && lane && String(entity.properties[swimProp] || '') !== lane.id) {
    updates[swimProp] = lane.id
  }

  if (Object.keys(updates).length > 0) {
    // On a reorderable board a card the reader may not update can still be
    // picked up, to move it within its column; a drop into another column
    // would change the card itself, so it is refused out loud.
    if (!canUpdate(entity)) {
      uiStore.error(t('kanban.moveForbidden'))
      return
    }
    try {
      await moveCard({ entity, updates })
    } catch {
      return // reported by the mutation
    }
  }
  if (at && at.placement !== 'onto') await reorder.onReorder(rowMove(entity, at))
}

// A drop beside a card as the reorder takes it. `onto` never gets here: it
// groups instead.
function rowMove(entity: Entity, at: BoardDropPosition) {
  return {
    itemId: entity.id,
    targetId: at.targetId,
    placement: at.placement === 'before' ? 'before' : 'after',
  } as const
}

const wall = useWallGrouping({
  cardType: () => kanbanConfig.value?.entity,
  relation: () => columnsFrom.value?.relation,
  columns: relationColumns,
  cards: () => entities.value,
  cardTitle: getCardTitle,
  canUpdate,
  refresh: refreshBoard,
})

// Cards update live, groups do not; a card in a group this reader has not
// loaded asks for the groups again.
watch([entities, relationColumns.columns], ([cards]) => relationColumns.noticeCards(cards))

// Groups move by their handle when the page's entity orders them: the
// `offered_by` relation is orderable from the anchor's side.
const groupsMovable = computed(() => {
  const anchor = relationColumns.anchor.value
  if (!isGrouping.value || !anchor) return false
  return schemaStore.getRelationType(anchor.relation)?.orderable?.outgoing === true
})

function sectionMovable(section: Section<BoardCard>): boolean {
  return groupsMovable.value && section.id !== OTHER_COLUMN
}

function onMoveSection(move: BoardSectionDropPosition) {
  void wall.moveGroup(move)
}

// Escape puts the name back and leaves the field, which then saves nothing.
function onRenameCancel(title: string, event: KeyboardEvent) {
  const input = event.target as HTMLInputElement
  input.value = title
  input.blur()
}

async function onRenameGroup(groupId: string, event: Event) {
  const input = event.target as HTMLInputElement
  const shown = await wall.renameGroup(groupId, input.value)
  if (shown !== undefined) input.value = shown
}

// A small tilt per loose note, stable across renders, so a pile looks like
// notes on a wall. Notes in a group lie straight.
function noteStyle(entity: Entity): Record<string, string> | undefined {
  if (!isNotes.value) return undefined
  if (isGrouping.value && relationColumns.columnOf(entity) !== OTHER_COLUMN) return undefined
  let h = 0
  for (const ch of entity.id) h = (h * 31 + ch.charCodeAt(0)) | 0
  return { '--note-tilt': `${((Math.abs(h) % 7) - 3) * 0.6}deg` }
}

// Cards slide to where a move put them, new cards and groups appear, and the
// card just dropped lights up once it lands. Only on walls and note boards:
// a work board's cards stay still.
const boardRef = ref<{ $el: HTMLElement }>()
const flip = useBoardFlip(
  computed(() => boardRef.value?.$el),
  () => boardSections.value,
  () => isWall.value || isNotes.value
)

// A failed or cancelled refetch is not the write's failure: the queries show
// their own error state, and a refetch that overlaps another is cancelled by it.
async function refreshBoard() {
  await relationColumns.refetch()
  await queryCache
    .invalidateQueries({ key: entityKeys.list(kanbanConfig.value?.entity ?? '') })
    .catch(() => {})
}

// cardTarget is the single source of truth for where a card goes, bound to each
// card's RouterLink. The edit-form branch must be reproduced exactly, or a
// cmd-clicked tab would land on the detail page while a plain click opens the
// form.
//
// The card is now a real <a> (TKT-3CSZRG), which supersedes the earlier
// role="button" + @keydown shim: an anchor is natively focusable and
// Enter-activatable, so the keyboard half of the contract comes for free and
// cmd/middle-click open a tab, which the shim could never do.
function cardTarget(entity: Entity): RouteLocationRaw {
  // Inside a page tab, Back and Cancel on the destination return to the tab.
  const fromPage = fromPageQuery(route)
  // The form opens on the card's ADDRESS, face included, so an edit from a
  // world-bound board edits the face the card showed and not its bare id, in
  // the board's world so the form loads the relations that world serves.
  if (kanbanConfig.value?.edit_form) {
    return editFormRoute(
      kanbanConfig.value.edit_form,
      entityRef(entity),
      worldParam.value,
      fromPage
    )
  }
  // The world rides along so the detail resolves the face the card showed.
  const path = `/entity/${entity.type}/${entity.id}`
  const query = { ...fromPage, ...(worldParam.value ? { world: worldParam.value } : {}) }
  return Object.keys(query).length ? { path, query } : path
}

/*
 * A plain click on a card opens the entity in the shell's overlay panel, over
 * the board, with its id in `?selected=` so a reload or a shared link reopens
 * it. Same contract as a list row (see EntityList): a modified or middle
 * click stays the link's own, so cmd-click still opens the card's page in a
 * new tab.
 */
const panel = useDetailPanel()

const selectedEntityId = computed(() => {
  const raw = route.query.selected
  const value = Array.isArray(raw) ? raw[raw.length - 1] : raw
  return typeof value === 'string' && value !== '' ? value : null
})

const selectedEntity = computed(() => {
  const id = selectedEntityId.value
  return id ? (entities.value.find((e) => e.id === id) ?? null) : null
})

function onCardClick(entity: Entity, event: MouseEvent) {
  if (event.defaultPrevented) return
  if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
  if (event.button !== 0) return
  // A link inside the card, such as a url field (TKT-0101IO4), handles its
  // own click; it stops the click before RouterLink sees it.
  const link = event.target instanceof Element ? event.target.closest('a') : null
  if (link && link !== event.currentTarget) return
  // Capture phase, so RouterLink's own handler does not navigate as well.
  event.preventDefault()
  event.stopPropagation()
  if (entity.id === selectedEntityId.value) return
  void router.replace({ query: { ...route.query, selected: entity.id } })
}

function closePanel() {
  const query = { ...route.query }
  delete query.selected
  void router.replace({ query })
}

function expandPanel() {
  if (selectedEntity.value) void router.push(cardTarget(selectedEntity.value))
}

watch(
  [selectedEntity, () => kanbanConfig.value?.entity],
  ([entity, entityType]) => {
    if (!entity || !entityType) {
      panel.clear()
      return
    }
    panel.show({
      component: EntityDetailPanel,
      props: {
        entityType: entity.type || entityType,
        entityId: entityRef(entity),
        onClose: closePanel,
        onExpand: expandPanel,
      },
      // Over the board rather than beside it: a board needs its full width.
      mode: 'overlay',
    })
  },
  { immediate: true }
)

// New opens the create form in a dialog over the board; the new card then
// opens in the detail panel, as if it had been clicked.
function refreshAfterCreate() {
  void queryCache.invalidateQueries({ key: entityKeys.list(kanbanConfig.value?.entity ?? '') })
}
// In an entity-page tab a new card is linked to the anchor first, so the
// refresh already shows it on the board.
const createModal = useCreateModal(
  async (entity) => {
    await tabScope.linkCreated(entity)
    refreshAfterCreate()
    void router.replace({ query: { ...route.query, selected: entity.id } })
  },
  async (entity) => {
    await tabScope.linkCreated(entity)
    refreshAfterCreate()
  }
)

// A relation-backed board offers Add in each column. The new card starts with
// an edge to the column's target, so it lands in the column it was added
// from; on a page tab it is linked to the anchor as well (linkCreated above).
// The Other column names no target, so its Add opens the plain form.
// A property-backed board offers it too: the new card starts with the column's
// value. A swimlane board has no column Add, so it keeps the header button.
const showColumnAdd = computed(
  () => !!kanbanConfig.value?.create_form && canCreate() && boardLanes.value.length === 0
)
const createPrefill = ref<{
  properties: Record<string, unknown>
  relations?: Record<string, { id: string; type: string }[]>
}>()
function onColumnAdd(section: Section<BoardCard>) {
  const relation = columnsFrom.value?.relation
  const target = relationColumns.targetType.value
  const property = kanbanConfig.value?.column_property
  if (relation && target && section.id !== OTHER_COLUMN) {
    createPrefill.value = {
      properties: {},
      relations: { [relation]: [{ id: section.id, type: target }] },
    }
  } else if (!columnsFrom.value && !isPlainWall.value && property && section.id) {
    createPrefill.value = { properties: { [property]: section.id } }
  } else {
    createPrefill.value = undefined
  }
  createModal.show()
}
// A column's prefill belongs to the one dialog it opened; New opens without.
watch(createModal.open, (open) => {
  if (!open) createPrefill.value = undefined
})

// Quick-add (TKT-IP4273S): a title input at the foot of every column and
// swimlane cell, when the board opts in with `quick_add: true` and the
// reader may create the type. `_actions.create` only hides the input; the
// create endpoint authorizes, validates, audits and applies the template.
const quickAddEnabled = computed(() => !!kanbanConfig.value?.quick_add && canCreate())

// "Add column" (TKT-1X5G3BP): a config write through the Configure API, so it
// shows only to someone who may configure. `/_me` is asked only on a board
// that offers it. The server refuses `add_column` on a board without an
// inline-enum column_property, and the save checks config:edit again.
const { data: me } = useMe(() => !!kanbanConfig.value?.add_column)
const addColumnTarget = computed<AddColumnTarget | null>(() => {
  const config = kanbanConfig.value
  if (!config?.add_column || !config.column_property || config.columns_from) return null
  if (!me.value?.can_configure) return null
  return { kanbanId: props.id, entityType: config.entity, property: config.column_property }
})

// The property the typed title goes in: the card's title property, else the
// type's primary one. The server's config check uses the same rule.
const quickAddTitleProperty = computed(
  () => kanbanConfig.value?.card.title || entityType.value?.primary || ''
)

function quickAddLabel(section: Section<BoardCard>, lane?: Swimlane<BoardCard>): string {
  return lane
    ? t('kanban.quickAddLaneLabel', { column: section.title, lane: lane.title })
    : t('kanban.quickAddLabel', { column: section.title })
}

// The create a quick-add sends: the title, the column's value and the lane's
// value. A relation-backed column is an edge to its target instead, and the
// Other column, a wall's pile and a plain wall name no value at all.
function quickAddBody(
  title: string,
  section: Section<BoardCard>,
  lane?: Swimlane<BoardCard>
): CreateEntity {
  const config = kanbanConfig.value
  const properties: Record<string, unknown> = { [quickAddTitleProperty.value]: title }
  const body: CreateEntity = { properties }
  if (worldParam.value) body.world = worldParam.value
  if (!config || isPlainWall.value) return body
  if (config.columns_from) {
    const target = relationColumns.targetType.value
    if (target && section.id !== OTHER_COLUMN) {
      body.relations = {
        [config.columns_from.relation]: { data: [{ type: target, id: section.id }] },
      }
    }
    return body
  }
  // A column or lane with an empty value collects the cards that have none,
  // so a card added there leaves the property unset.
  if (section.id) properties[config.column_property] = section.id
  if (lane?.id && config.swimlane_property) properties[config.swimlane_property] = lane.id
  return body
}

// Creates one card. Resolves to the message to show under the input, or ''
// when the card was made. A refused create keeps the typed text; a card that
// was made but could not be linked to the page clears it, since retrying
// would make a second card.
async function quickAdd(
  title: string,
  section: Section<BoardCard>,
  lane?: Swimlane<BoardCard>
): Promise<string> {
  const config = kanbanConfig.value
  if (!config) return t('kanban.quickAddFailed')
  let created: Entity
  try {
    created = await entitiesStore.create(config.entity, quickAddBody(title, section, lane))
  } catch (err) {
    return getErrorMessage(err, t('kanban.quickAddFailed'))
  }
  if (created.warnings?.length) {
    const warnings = created.warnings.map((w) => w.detail || w.code).join('; ')
    uiStore.warning(t('kanban.quickAddWarnings', { warnings }))
  }
  try {
    await tabScope.linkCreated(created)
  } catch (err) {
    uiStore.error(getErrorMessage(err, t('kanban.quickAddFailed')))
  }
  flip.flash(created.id)
  await queryCache.invalidateQueries({ key: entityKeys.list(config.entity) })
  // The board's filters, query scope or filter controls can hide the new
  // card. Say so, or the facilitator types it again.
  if (!filteredEntities.value.some((e) => e.id === created.id)) {
    uiStore.info(t('kanban.quickAddHidden', { title }))
  }
  return ''
}

// No lifecycle plumbing: the query fetches on mount, re-keys when
// props.id switches boards, and refetches in the background when
// useEvents invalidates ['entities', <type>] on SSE entity events.
</script>

<template>
  <div class="kanban-view" :data-testid="`page-state-${pageState}`">
    <!-- Painted by the app shell in its fixed header band; see PageHeaderContent. -->
    <PageHeaderContent :title="kanbanConfig?.title || props.id">
      <template #actions>
        <BackButton v-if="backTarget" :target="backTarget" />
        <RlButton
          v-for="b in boardActions"
          :key="b.id"
          variant="secondary"
          :loading="batchAction.pending.value"
          :pending-label="t('entity.llmBatch.running')"
          @click="runBoardAction(b.id, b.action)"
        >
          {{ b.action.label || b.id }}
        </RlButton>
        <RlButton
          v-if="kanbanConfig?.create_form && canCreate() && !showColumnAdd"
          variant="primary"
          icon="plus"
          @click="createModal.show"
        >
          {{ t('common.new') }}
        </RlButton>
      </template>

      <template #tools>
        <SearchBox
          ref="searchBoxRef"
          :model-value="searchQuery"
          :placeholder="searchPlaceholder"
          @update:model-value="handleSearchUpdate"
        />
        <FilterBar
          v-if="kanbanConfig?.filter_controls?.length"
          ref="filterBarRef"
          :config="kanbanConfig"
          :entity-type="entityType"
          :filters="filters"
          @filter="(f: FilterState) => writeToQuery(f)"
        />
        <SortMenu v-model="sortSpecs" :options="sortOptions" />
      </template>
    </PageHeaderContent>

    <!--
      A board under a world is a PROJECTION: each card is one entity at the
      face the world resolved, and an entity with no face here has no card.
      Cards move — a drag writes the face the card shows — so the banner no
      longer claims the board is read-only; a card the principal may not write
      simply refuses the drag through `_actions`, as in the default world.
    -->
    <div v-if="isWorldBound && !loadError && (worldBanner || projectionNote)" class="world-banner">
      <!--
        Both halves are operator config: the ANNOUNCEMENT (`banner:`) and the
        NOTE (`messages.projection`, only on a board of a faced type). Neither
        declared: no banner (TKT-5SZG2L).
      -->
      <span v-if="worldBanner" class="world-banner__label">
        {{ worldBanner }}
      </span>
      <span v-if="projectionNote" class="world-banner__note">
        {{ projectionNote }}
      </span>
    </div>

    <!-- eslint-disable-next-line vue/no-v-html -- sanitized by renderMarkdown -->
    <div v-if="headerHtml" class="view-info view-info--top" v-html="headerHtml" />

    <div v-if="truncated" class="truncation-banner" role="alert">
      {{ t('kanban.truncated', { shown: entities.length, total: totalCount }) }}
    </div>

    <RlStatusRegion v-if="loading">{{ t('kanban.loading') }}</RlStatusRegion>

    <!-- The session or workspace screen says why (BUG-ZL4K7QW). -->
    <div v-else-if="loadError && accessRefusal" />
    <RlStatusRegion v-else-if="loadError" tone="error">{{ loadError }}</RlStatusRegion>

    <!-- The card is a real link, so cmd/middle-click opens a tab. The board
         wraps it in the drag source. -->
    <RlSwimlaneBoard
      v-else-if="boardLanes.length"
      class="kanban-board"
      role="group"
      :aria-label="boardLabel"
      :lanes="boardLanes"
      :columns="boardSections"
      :show-add="false"
      :show-add-section="!!addColumnTarget"
      :can-move="canMoveCard"
      :selected-id="selectedEntityId ?? undefined"
      collapsible
      @move="onMove"
      @toggle-lane="toggleLane"
      @collapse-section="collapseColumn"
      @expand-section="expandColumn"
    >
      <template #card="{ item }">
        <RouterLink
          class="kanban-card"
          :to="cardTarget(item.entity)"
          :aria-label="item.title"
          @click.capture="onCardClick(item.entity, $event)"
        >
          <div class="card-id">{{ item.id }}</div>
          <!--
                Per-CARD face provenance (TKT-ILT1WD), beside the title, the same
                place and the same component the list uses. WorldBadge renders
                only for a substitute, so an ordinary board shows nothing.
              -->
          <div class="card-title text-wrap-anywhere">
            {{ item.title
            }}<WorldBadge :world="item.entity._world" :entity-type="item.entity.type" /><LeaseBadge
              :lease="item.entity._lease"
            />
          </div>
          <CardFieldList
            :fields="resolvedCardFields(item.entity)"
            :entity-type="kanbanConfig?.entity"
          />
        </RouterLink>
      </template>
      <template v-if="addColumnTarget" #addSection>
        <KanbanAddColumn :target="addColumnTarget" />
      </template>
      <template v-if="quickAddEnabled" #footer="{ section, lane }">
        <KanbanQuickAdd
          :label="quickAddLabel(section, lane)"
          :submit="(title: string) => quickAdd(title, section, lane)"
        />
      </template>
    </RlSwimlaneBoard>

    <RlBoard
      v-else
      ref="boardRef"
      class="kanban-board"
      :class="{
        'kanban-board--single': boardSections.length === 1,
        'kanban-board--wall': isWall,
        'kanban-board--grouping': isGrouping,
        'kanban-board--notes': isNotes,
      }"
      role="group"
      :aria-label="boardLabel"
      :sections="boardSections"
      :show-add="showColumnAdd"
      :show-add-section="!!addColumnTarget"
      :can-move="boardCanMove"
      :reorder="reorder.reorderable.value"
      :group="isGrouping"
      :sections-movable="sectionMovable"
      :selected-id="selectedEntityId ?? undefined"
      :collapsible="!isWall"
      @move="onMove"
      @move-section="onMoveSection"
      @add="onColumnAdd"
      @collapse-section="collapseColumn"
      @expand-section="expandColumn"
    >
      <!--
            A plain wall is one grid and needs no heading. On a grouping wall
            the pile says what it is, and a group's name is edited in place.
          -->
      <template v-if="isWall" #heading="{ section }">
        <div v-if="!isPlainWall" class="wall-heading">
          <span v-if="section.id === OTHER_COLUMN" class="wall-heading__pile">
            {{ t('kanban.pile') }}
          </span>
          <input
            v-else-if="wall.renamable(section.id)"
            class="wall-heading__title"
            :value="section.title"
            :aria-label="t('kanban.groupName', { title: section.title })"
            @change="onRenameGroup(section.id, $event)"
            @keydown.enter="!$event.isComposing && ($event.target as HTMLInputElement).blur()"
            @keydown.esc="onRenameCancel(section.title, $event)"
          />
          <span v-else class="wall-heading__title">{{ section.title }}</span>
          <span class="wall-heading__count">{{ section.items.length }}</span>
        </div>
      </template>
      <template #card="{ item }">
        <RouterLink
          class="kanban-card"
          :style="noteStyle(item.entity)"
          :to="cardTarget(item.entity)"
          :aria-label="item.title"
          @click.capture="onCardClick(item.entity, $event)"
        >
          <div v-if="!isNotes" class="card-id">{{ item.id }}</div>
          <!--
                Per-CARD face provenance (TKT-ILT1WD), beside the title, the same
                place and the same component the list uses. WorldBadge renders
                only for a substitute, so an ordinary board shows nothing.
              -->
          <div class="card-title text-wrap-anywhere">
            {{ item.title
            }}<WorldBadge :world="item.entity._world" :entity-type="item.entity.type" /><LeaseBadge
              :lease="item.entity._lease"
            />
          </div>
          <CardFieldList
            :fields="resolvedCardFields(item.entity)"
            :entity-type="kanbanConfig?.entity"
          />
        </RouterLink>
      </template>
      <template v-if="quickAddEnabled" #footer="{ section }">
        <KanbanQuickAdd
          :label="quickAddLabel(section)"
          :submit="(title: string) => quickAdd(title, section)"
        />
      </template>
      <template v-if="addColumnTarget" #addSection>
        <KanbanAddColumn :target="addColumnTarget" />
      </template>
    </RlBoard>

    <!-- Sits after every board branch (loading/error/simple/swimlane) so it
         renders once regardless of state, and outside the board's horizontal
         scroll container so it stays visible on a wide board. -->
    <!-- eslint-disable-next-line vue/no-v-html -- sanitized by renderMarkdown -->
    <div v-if="footerHtml" class="view-info view-info--bottom" v-html="footerHtml" />

    <InlineCreateFormModal
      v-if="createModal.open.value && kanbanConfig?.create_form"
      :show="true"
      :form-id="kanbanConfig.create_form"
      :entity-type="kanbanConfig.entity"
      :world="worldParam"
      :prefill="createPrefill"
      :add-another="!createPrefill"
      @close="createModal.close"
      @created="createModal.created"
      @created-another="createModal.createdAnother"
    />

    <LLMBatchProposalDialog
      v-if="batchAction.result.value"
      :batch="batchAction.result.value.batch"
      :entity-type="batchAction.result.value.entityType"
      :label="batchAction.result.value.label"
      @close="batchAction.close"
      @applied="void refreshBoard()"
    />
  </div>
</template>

<style scoped>
/* A wall wraps its columns instead of scrolling sideways, so every group
   stays in view. On a grouping wall Other is the pile across the top. */
.kanban-board--wall {
  flex-wrap: wrap;
  align-content: flex-start;
  overflow-x: hidden;
  overflow-y: auto;
  gap: var(--rl-space-4);
}
.kanban-board--wall :deep(.rl-board-column) {
  max-height: none;
}
.kanban-board--wall :deep(.rl-board-column__cards) {
  overflow: visible;
}
.kanban-board--grouping :deep(.rl-board-column[data-section-id='__other__']) {
  order: -1;
  flex-basis: 100%;
  width: auto;
  min-height: 140px;
  padding: var(--rl-space-3);
  border: 1px dashed var(--rl-color-border-strong);
  border-radius: var(--rl-radius-lg);
}
.kanban-board--grouping
  :deep(.rl-board-column[data-section-id='__other__'] .rl-board-column__cards) {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
  align-content: start;
  gap: var(--rl-space-4);
  min-height: 90px;
}
/* A group is a card of its own: a solid, tinted panel, coloured by
   `style_from` when the board has one. */
.kanban-board--grouping :deep(.rl-board-column:not([data-section-id='__other__'])) {
  width: 300px;
  padding: var(--rl-space-3);
  border: 1px solid var(--rl-color-border);
  border-radius: var(--rl-radius-lg);
  background: var(--rl-section-tint, var(--rl-tag-blue-bg));
  box-shadow: var(--rl-shadow-sm);
}
.kanban-board--grouping :deep(.rl-board-column--target) {
  border-color: var(--rl-color-accent);
}
.wall-heading {
  display: flex;
  align-items: center;
  gap: var(--rl-space-2);
  margin-bottom: var(--rl-space-3);
  /* Room for the column's drag handle in the corner. */
  padding-right: var(--rl-space-6);
}
.wall-heading__pile {
  flex: 1;
  font-size: var(--font-size-sm);
  color: var(--rl-color-text-muted);
}
.wall-heading__title {
  flex: 1;
  min-width: 0;
  padding: 2px 6px;
  border: 1px solid transparent;
  border-radius: var(--rl-radius-md);
  background: transparent;
  color: var(--rl-color-text);
  font: inherit;
  font-size: var(--font-size-base);
  font-weight: 700;
}
.wall-heading__title:hover {
  border-color: var(--rl-color-border);
}
.wall-heading__title:focus {
  border-color: var(--rl-color-focus);
  background: var(--rl-color-bg);
  outline: none;
}
.wall-heading__count {
  font-size: var(--font-size-sm);
  color: var(--rl-color-text-muted);
}

/* Sticky-note cards (`card.style: note`). */
.kanban-board--notes .kanban-card {
  min-height: 90px;
  border: none;
  border-radius: 3px;
  background: var(--rl-tag-yellow-bg);
  color: var(--rl-color-text);
  box-shadow: 0 3px 8px rgb(0 0 0 / 25%);
  transform: rotate(var(--note-tilt, 0deg));
}
.kanban-board--notes .kanban-card:hover {
  box-shadow: 0 5px 12px rgb(0 0 0 / 30%);
}
.kanban-board--notes .kanban-card .card-title {
  color: inherit;
  font-size: var(--font-size-base);
  line-height: 1.35;
  margin-bottom: 0;
}
/* In a group the notes lie straight (see noteStyle) and a little smaller. */
.kanban-board--grouping :deep(.rl-board-column:not([data-section-id='__other__'])) .kanban-card {
  min-height: 0;
}
.kanban-board--grouping
  :deep(.rl-board-column:not([data-section-id='__other__']))
  .kanban-card
  .card-title {
  font-size: var(--font-size-sm);
}
/* A board with one column uses the full width and wraps its cards. */
.kanban-board--single :deep(.rl-board-column) {
  flex: 1;
  width: auto;
}
.kanban-board--single :deep(.rl-board-column__cards) {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  align-content: start;
  gap: var(--rl-space-4);
}

/* The horizontal scroll belongs to the board containers, NOT this page wrapper.
   With overflow-x here, a board wider than the viewport dragged the page title,
   filter bar, truncation banner, and info regions sideways along with the
   columns. Scoping it to the boards keeps page furniture fixed. */
.kanban-view {
  max-width: 100%;
  /* Fill the pane so the board scrolls inside it and the filters and column
     headings stay put. */
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: 0;
}

.truncation-banner {
  padding: 10px 16px;
  margin-bottom: 16px;
  border: 1px solid #f59e0b;
  border-radius: var(--radius-lg);
  background: rgba(245, 158, 11, 0.12);
  color: var(--rl-color-text);
  font-size: var(--font-size-base);
}

.world-banner {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--space-xs);
  margin-bottom: var(--space-md);
  padding: var(--space-sm) var(--space-md);
  background: color-mix(in srgb, var(--rl-color-accent) 10%, transparent);
  border: 1px solid color-mix(in srgb, var(--rl-color-accent) 30%, transparent);
  border-radius: var(--radius-md);
}

.world-banner__label {
  font-size: var(--font-size-base);
  color: var(--rl-color-text);
  font-weight: 500;
}

.world-banner__note {
  font-size: var(--font-size-sm);
  color: var(--rl-color-text-muted);
}

/* The list item exists purely for <ul>/<li> semantics; `display: contents`
   removes its box so the .kanban-card anchor inside remains the flex item of
   .column-cards / .swimlane-cell, exactly as it was before the card became a
   link. RouterLink cannot render an <li> itself. */
/* The library boards set their own gutters; the page already has one. */
.kanban-board {
  flex: 1;
  min-height: 0;
  padding-left: 0;
  padding-right: 0;
}

/* Matches the library's task card, so the board reads as one component. */
.kanban-card {
  display: block;
  padding: var(--rl-space-3) var(--rl-space-4);
  border: 1px solid var(--rl-color-border);
  border-radius: var(--rl-radius-lg);
  background: var(--rl-color-bg);
  transition:
    box-shadow 120ms ease,
    border-color 120ms ease;
  /* A real link, so it must not pick up link colour or underline. */
  color: inherit;
  text-decoration: none;
}

.kanban-card:hover {
  border-color: var(--rl-color-border-strong);
  box-shadow: var(--rl-shadow-sm);
}

.kanban-card:focus-visible {
  outline: 2px solid var(--rl-color-focus);
  outline-offset: 1px;
}

.card-id {
  font-family: monospace;
  font-size: var(--font-size-xs);
  color: var(--rl-color-text-muted);
  margin-bottom: 4px;
}

.card-title {
  font-size: var(--font-size-base);
  font-weight: 500;
  color: var(--rl-color-text);
  margin-bottom: 8px;
}
</style>
