<script setup lang="ts">
import { workspaceReadOnly } from '@/api/workspaceReadOnly'
import FieldLabelRow from './FieldLabelRow.vue'
import MarkdownHelp from './MarkdownHelp.vue'
import { ref, computed, onMounted, watch } from 'vue'
import { I18nT, useI18n } from 'vue-i18n'
import { RouterLink, useRouter } from 'vue-router'
import SlimSelect from 'slim-select/vue'
import 'slim-select/styles'
import { useSchemaStore } from '@/stores'
import { getEntityRelations, searchEntities, getEntity, getErrorMessage, refusedSearchReason } from '@/api'
import { SEARCH_DEBOUNCE_MS } from '@/utils/searchTiming'
import { entityDisplayTitle } from '@/utils/entityDisplay'
import InlineCreateFormModal from './InlineCreateFormModal.vue'
// The shared boolean widget, rather than a local `<input type="checkbox">`.
// This file used to hand-roll the same custom-drawn checkbox (TKT-CBSTYLE), so
// a fix to the glyph had to be made twice — and the second copy was missed.
import CheckboxWidget from '@/widgets/CheckboxWidget.vue'
import { useInlineCreate } from '@/composables/useInlineCreate'
import type { FormFieldOrRelation, RelationProperty } from '@/types/config'
import type { RelationEntry, Entity } from '@/types/entity'
import type { PropertyDef } from '@/types/schema'
import { addressedEntry, type RelationCardState } from './relationsPatch'
import { faceCandidates, offersFace, widenWorlds } from './familyCandidates'
import { DEFAULT_WORLD, useWorld } from '@/composables/useWorld'
import type { RelationAffordance } from '@/types'
import { ORDER_PROPERTY_OUT, ORDER_PROPERTY_IN, isNumericProperty } from '@/types/schema'
import { computeNewOrder, extractFiniteNumber } from '@/composables/useRelationReorder'
import RlButton from 'rela-components/components/common/RlButton.vue'
import RlSpinner from 'rela-components/components/common/RlSpinner.vue'
import { entityRef, refBareId } from '@/utils/entityRef'

// Re-export so existing `import type { RelationCardState } from './RelationCards.vue'`
// callers keep working without a churn rename.
export type { RelationCardState }

const props = defineProps<{
  field: FormFieldOrRelation
  entityType: string
  entityId: string
  // TKT-G7N5: per-relation-type affordance verdict from the server.
  // Undefined / fields all-undefined = default (everything allowed).
  // `creatable === false` hides the + Add button; `removable === false`
  // hides every per-link x; `fields[name].writable === false` disables
  // the inline meta-field input. Per-relation-type uniform.
  verdict?: RelationAffordance
}>()

const emit = defineEmits<{
  'cards-changed': [payload: RelationCardState]
}>()

const router = useRouter()
const schemaStore = useSchemaStore()
const { world } = useWorld()
const { t, locale } = useI18n()

// State
const entries = ref<RelationEntry[]>([])
const originalEntries = ref<RelationEntry[]>([])
const entityCache = ref<Map<string, Entity>>(new Map())
const loading = ref(false)
const error = ref<string | null>(null)

// Track which entries have been touched
const addedIds = ref<Set<string>>(new Set())
const removedIds = ref<Set<string>>(new Set())
const updatedIds = ref<Set<string>>(new Set())

// Add relation state
const showAddSearch = ref(false)
const searchQuery = ref('')
const searchResults = ref<Entity[]>([])
const searching = ref(false)
const refusedReason = ref('')
const selectedTarget = ref<Entity | null>(null)
const newMeta = ref<Record<string, unknown>>({})

const isIncoming = computed(() => props.field.direction === 'incoming')

// Whether a source picks a face: an incoming content-scoped edge from a type
// with faces belongs to one face of its source, so each face is a separate
// card, keyed by address.
function picksFace(sourceType: string): boolean {
  return (
    isIncoming.value &&
    relationType.value?.scope === 'content' &&
    Object.keys(schemaStore.getEntityType(sourceType)?.faces ?? {}).length > 0
  )
}

function candidateKey(e: Entity): string {
  return picksFace(e.type) ? entityRef(e) : e.id
}

// The schema label of the entity type a card points at, or '' when unknown.
function entryTypeLabel(entry: RelationEntry): string {
  if (!entry.type) return ''
  return schemaStore.getEntityType(entry.type)?.label || entry.type
}

// The face label of a card, or '' for an edge that belongs to no face.
function entryFaceLabel(entry: RelationEntry): string {
  return entry.face ? schemaStore.faceLabel(entry.type ?? '', entry.face) : ''
}

// TKT-G7N5: per-relation-type affordance helpers. Defaults preserve
// today's behavior — buttons render unless explicitly denied.
// A read-only workspace refuses the link as it refuses any write.
const canCreate = computed(() => props.verdict?.creatable !== false && !workspaceReadOnly.value)
const canRemove = computed(() => props.verdict?.removable !== false)

// Per-meta-field disabled lookup. Returns true when the verdict
// reports writable=false for the named meta field. Absence in the
// fields map = writable default.
function isMetaFieldDisabled(propName: string): boolean {
  return props.verdict?.fields?.[propName]?.writable === false
}

const relationType = computed(() => {
  if (!props.field.relation) return undefined
  return schemaStore.getRelationType(props.field.relation)
})

// Label resolution (DEC-6C1NAA): an authored form label wins, then the
// metamodel's own label for the relation type, then the raw relation id.
// Mirrors RelationPicker — the cleanup migration strips a form label that
// duplicates the metamodel label, so the SPA must read it back here.
// Incoming cards show edges pointing AT us, so the inverse label applies.
// Mirrors RelationPicker and the server's relationDisplayLabel.
const relationLabel = computed(
  () =>
    props.field.label ||
    (isIncoming.value ? relationType.value?.inverse?.label : undefined) ||
    relationType.value?.label ||
    props.field.relation ||
    ''
)

// Mirrors RelationPicker: authored help wins, then the relation type's own
// description from the schema.
const help = computed(() => props.field.help || relationType.value?.description || '')

const relationProperties = computed<Record<string, PropertyDef>>(() => {
  return relationType.value?.properties ?? {}
})

const targetTypes = computed(() => {
  if (!relationType.value) return []
  return isIncoming.value ? relationType.value.from : relationType.value.to
})

const fieldProperties = computed<RelationProperty[]>(() => props.field.properties ?? [])

const canLink = computed(() => {
  if (!selectedTarget.value) return false
  for (const prop of fieldProperties.value) {
    if (prop.required && !newMeta.value[prop.property]) return false
  }
  return true
})

const hasPendingChanges = computed(() => {
  return addedIds.value.size > 0 || removedIds.value.size > 0 || updatedIds.value.size > 0
})

// Load relations on mount
onMounted(() => {
  loadRelations()
})

async function loadRelations() {
  if (!props.field.relation) return
  loading.value = true
  error.value = null
  try {
    const direction = props.field.direction === 'incoming' ? 'incoming' : undefined
    const loaded = await getEntityRelations(
      props.entityType,
      props.entityId,
      props.field.relation,
      direction
    )
    // Rows are keyed by address: two faces of one source are two edges.
    // An unordered widget groups them per face; an ordered one keeps the
    // stored order.
    const rows = loaded.map(addressedEntry)
    if (!isOrderable.value) rows.sort((x, y) => (x.face ?? '').localeCompare(y.face ?? ''))
    entries.value = rows
    // Deep copy for diffing
    originalEntries.value = JSON.parse(JSON.stringify(entries.value))
    // Reset change tracking
    addedIds.value.clear()
    removedIds.value.clear()
    updatedIds.value.clear()
    // Fetch entity details in parallel.
    // Use entry.type (populated since TKT-ZEKO4) so the URL resolves the
    // correct plural — passing '' here builds `/api/v1/s/<id>` which 404s
    // and leaves the title cache empty, surfacing as a bare ID in the UI.
    // We only need the display name: `_title` is always serialized by the
    // backend (metamodel-aware), so request just id/type and let
    // entityDisplayTitle read `_title`.
    const uncached = entries.value.filter((entry) => !entityCache.value.has(entry.id))
    const results = await Promise.allSettled(
      uncached.map((entry) =>
        getEntity(entry.type ?? '', entry.id, { fields: 'id,type' }).then((entity) => ({
          id: entry.id,
          entity,
        }))
      )
    )
    for (const result of results) {
      if (result.status === 'fulfilled') {
        entityCache.value.set(result.value.id, result.value.entity)
      }
    }
  } catch (err) {
    error.value = getErrorMessage(err, t('form.relation.loadFailed'))
  } finally {
    loading.value = false
  }
}

function getEntityTitle(id: string): string {
  const entity = entityCache.value.get(id)
  if (!entity) return id
  return entityDisplayTitle(entity)
}

// entityTarget is the entity route for a related entry, bound to a RouterLink so
// cmd/middle-click opens a tab.
// Nil: returns undefined when the entry is not in entityCache (its type is
// unknown, so no route can be built). The template then renders a plain span —
// the same inert behaviour this had before, rather than a broken link.
function entityTarget(id: string): string | undefined {
  const entity = entityCache.value.get(id)
  if (!entity) return undefined
  return `/entity/${entity.type}/${id}`
}

// openRelationHistory navigates to the relation's version history. Only offered
// for OUTGOING relations: the FROM entity owns a relation's history (the current
// entity is the `from`, the entry is the `to`), so an incoming card would be
// looking at an edge owned by the OTHER endpoint.
function openRelationHistory(targetId: string) {
  const relType = props.field.relation
  if (!relType) return
  router.push(
    `/relation-history/${encodeURIComponent(props.entityType)}/${encodeURIComponent(props.entityId)}` +
      `/${encodeURIComponent(relType)}/${encodeURIComponent(targetId)}`
  )
}

function emitUpdate() {
  const added: RelationCardState['added'] = []
  const removed: string[] = [...removedIds.value]
  const updated: RelationCardState['updated'] = []

  for (const entry of entries.value) {
    if (addedIds.value.has(entry.id)) {
      added.push({ targetId: entry.id, meta: entry.meta ? { ...entry.meta } : undefined })
    } else if (updatedIds.value.has(entry.id)) {
      updated.push({ targetId: entry.id, meta: entry.meta ? { ...entry.meta } : {} })
    }
  }

  emit('cards-changed', {
    entries: entries.value,
    added,
    removed,
    updated,
  })
}

// Property editing - mutate in-place to preserve component instances (SlimSelect etc.)
function updateProperty(entryId: string, property: string, value: unknown) {
  const entry = entries.value.find((e) => e.id === entryId)
  if (!entry) return
  if (!entry.meta) entry.meta = {}
  entry.meta[property] = value

  // Mark as updated (unless it was newly added - those are already tracked)
  if (!addedIds.value.has(entryId)) {
    updatedIds.value.add(entryId)
  }
  emitUpdate()
}

function getPropertyDef(propName: string): PropertyDef | undefined {
  return relationProperties.value[propName]
}

function getEnumValues(propName: string): string[] {
  const def = getPropertyDef(propName)
  if (!def) return []
  if (def.values?.length) return def.values
  const customType = schemaStore.customTypes.get(def.type)
  if (customType?.values?.length) return customType.values
  return []
}

function getInputType(propName: string): string {
  const def = getPropertyDef(propName)
  if (!def) return 'text'
  if (def.type === 'date') return 'date'
  if (isNumericProperty(def)) return 'number'
  if (def.type === 'boolean') return 'checkbox'
  return 'text'
}

// Memoized SlimSelect data per property name — stable references prevent
// the deep watcher on :data from calling setData and resetting selection.
const slimDataCache = new Map<string, { text: string; value: string; placeholder?: boolean }[]>()

function slimSelectData(propName: string) {
  // Keyed by language too: the placeholder row is interface text.
  const cacheKey = `${locale.value}:${propName}`
  const cached = slimDataCache.get(cacheKey)
  if (cached) return cached
  const values = getEnumValues(propName)
  const data = [
    { text: t('widgets.select.placeholder'), value: '', placeholder: true as const },
    ...values.map((v) => ({ text: v, value: v })),
  ]
  slimDataCache.set(cacheKey, data)
  return data
}

const slimSettings = { showSearch: false, allowDeselect: true }

function handleSlimUpdate(entryId: string, property: string, value: string | string[]) {
  const strVal = Array.isArray(value) ? value[0] || '' : value
  updateProperty(entryId, property, strVal)
}

function isEnum(propName: string): boolean {
  return getEnumValues(propName).length > 0
}

function isBoolean(propName: string): boolean {
  const def = getPropertyDef(propName)
  return def?.type === 'boolean'
}

// Search for add
let searchTimeout: ReturnType<typeof setTimeout> | null = null

watch(searchQuery, (q) => {
  if (searchTimeout) clearTimeout(searchTimeout)
  if (!q.trim()) {
    searchResults.value = []
    return
  }
  searchTimeout = setTimeout(() => doSearch(q), SEARCH_DEBOUNCE_MS)
})

// The search rows of one type. A source that picks a face is searched in
// every readable world, one row per face. The search names the relation, so
// each row says whether the principal may create this edge from its face
// (`linkable`), and only those faces are offered (offersFace).
async function searchType(q: string, type: string): Promise<Entity[]> {
  if (!picksFace(type)) return (await searchEntities(q, { type })).data
  const ambient = world.value || schemaStore.defaultWorld || DEFAULT_WORLD
  const worlds = [ambient, ...widenWorlds(schemaStore.worlds, ambient)]
  const link = { relation: props.field.relation ?? '', direction: 'incoming' as const }
  const lists = await Promise.all(
    worlds.map((w) => searchEntities(q, { type, world: w, link }).then((r) => r.data))
  )
  return faceCandidates(lists).filter(offersFace)
}

async function doSearch(q: string) {
  searching.value = true
  refusedReason.value = ''
  try {
    const responses = await Promise.all(targetTypes.value.map((type) => searchType(q, type)))
    const allResults = responses.flat()
    // Exclude already-linked entities (including pending adds)
    const linkedIds = new Set(entries.value.map((e) => e.id))
    linkedIds.add(props.entityId)
    searchResults.value = allResults.filter(
      (e) => !linkedIds.has(candidateKey(e)) && e.id !== props.entityId
    )
  } catch (err) {
    searchResults.value = []
    refusedReason.value = refusedSearchReason(err)
  } finally {
    searching.value = false
  }
}

function selectTarget(entity: Entity) {
  // Clear any inline-create notice: picking a DIFFERENT target must not keep
  // showing "Created <other thing>" next to it. handleInlineCreated re-sets it
  // after this call.
  justCreated.value = null
  selectedTarget.value = entity
  searchQuery.value = ''
  searchResults.value = []
  // Initialize meta with empty values
  newMeta.value = {}
  for (const prop of fieldProperties.value) {
    newMeta.value[prop.property] = ''
  }
}

// Inline-create targets for this relation's candidate types (TKT-OMUD56).
// Presence is the affordance: the server lists a type only when the principal
// may create it and a form resolves. Empty inside an already-nested form.
const inlineCreateTargets = useInlineCreate(targetTypes)

const showCreateModal = ref(false)
const createTargetType = ref('')
const createFormId = ref('')
// Set after an inline create so the user can see the entity exists even if
// they then abandon the link step — the entity is already persisted, and
// silently closing would hide that (RR-3UOH1I).
const justCreated = ref<string | null>(null)

function openCreateModal(target: { entityType: string; formId: string }) {
  createTargetType.value = target.entityType
  createFormId.value = target.formId
  showCreateModal.value = true
}

// Route the new entity into the normal link flow rather than linking it
// outright: a relation with required edge properties still needs them filled,
// and selectTarget is exactly the state that asks for them.
// Clear the form id too, so the modal component unmounts rather than lingering
// hidden with its stale focus/modal-stack state.
function closeCreateModal() {
  showCreateModal.value = false
  createFormId.value = ''
}

function handleInlineCreated(entity: Entity) {
  closeCreateModal()
  // Order matters: selectTarget clears the notice (so picking a DIFFERENT
  // target later doesn't keep showing a stale "Created …"), so set it after.
  selectTarget(entity)
  justCreated.value = entityDisplayTitle(entity)
}

function addRelation() {
  if (!selectedTarget.value || !props.field.relation) return
  error.value = null

  // A new incoming content edge from a faced peer belongs to the face the
  // user picked, so it is keyed by that address.
  const targetId = candidateKey(selectedTarget.value)
  const face =
    targetId === selectedTarget.value.id ? undefined : targetId.slice(targetId.indexOf('@') + 1)
  const meta = fieldProperties.value.length > 0 ? { ...newMeta.value } : undefined

  // Add to local entries
  const newEntry: RelationEntry = {
    id: targetId,
    type: selectedTarget.value.type,
    direction: isIncoming.value ? 'incoming' : 'outgoing',
    face,
    meta,
  }
  entries.value.push(newEntry)
  addedIds.value.add(targetId)

  // Cache the entity
  entityCache.value.set(targetId, selectedTarget.value)

  // Reset add form
  selectedTarget.value = null
  newMeta.value = {}
  showAddSearch.value = false
  justCreated.value = null

  emitUpdate()
}

function removeRelation(targetId: string) {
  if (!props.field.relation) return
  error.value = null

  // Remove from entries
  entries.value = entries.value.filter((e) => e.id !== targetId)

  if (addedIds.value.has(targetId)) {
    // Was a pending add - just remove from added set
    addedIds.value.delete(targetId)
  } else {
    // Was an existing relation - track as removed
    removedIds.value.add(targetId)
    updatedIds.value.delete(targetId)
  }

  emitUpdate()
}

function cancelAdd() {
  justCreated.value = null
  showAddSearch.value = false
  selectedTarget.value = null
  searchQuery.value = ''
  searchResults.value = []
  newMeta.value = {}
}

function entryStatus(id: string): 'added' | 'updated' | null {
  if (addedIds.value.has(id)) return 'added'
  if (updatedIds.value.has(id)) return 'updated'
  return null
}

// --- Drag-to-reorder (orderable relations) ---
//
// Native HTML5 DnD, following the pattern from KanbanView.vue. We only
// surface drag handles when the relation type declares the relevant side
// as orderable. The write goes through the existing
// RelationCardState.updated channel — the parent form's PATCH flow picks
// up the new order property and sends it as `meta._order_out` or
// `meta._order_in`.

// Which managed order property applies to this card section, or '' when
// not orderable on this side.
const orderProperty = computed<string>(() => {
  const o = relationType.value?.orderable
  if (!o) return ''
  if (isIncoming.value) {
    return o.incoming ? ORDER_PROPERTY_IN : ''
  }
  return o.outgoing ? ORDER_PROPERTY_OUT : ''
})

const isOrderable = computed(() => orderProperty.value !== '')

const draggedId = ref<string | null>(null)
const dragOverId = ref<string | null>(null)

function onDragStart(event: DragEvent, id: string) {
  if (!isOrderable.value) return
  draggedId.value = id
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', id)
  }
}

function onDragOver(event: DragEvent, id: string) {
  if (!isOrderable.value || !draggedId.value || draggedId.value === id) return
  event.preventDefault()
  if (event.dataTransfer) {
    event.dataTransfer.dropEffect = 'move'
  }
  dragOverId.value = id
}

function onDragLeave(id: string) {
  if (dragOverId.value === id) {
    dragOverId.value = null
  }
}

function onDrop(event: DragEvent, targetId: string) {
  if (!isOrderable.value) return
  event.preventDefault()
  const movedId = draggedId.value
  draggedId.value = null
  dragOverId.value = null
  if (!movedId || movedId === targetId) return

  const fromIndex = entries.value.findIndex((e) => e.id === movedId)
  const toIndex = entries.value.findIndex((e) => e.id === targetId)
  if (fromIndex === -1 || toIndex === -1) return

  // Reorder the local list optimistically.
  const [moved] = entries.value.splice(fromIndex, 1)
  entries.value.splice(toIndex, 0, moved)

  // Compute the new order value from the neighbours at the moved item's
  // new position.
  const newIdx = entries.value.findIndex((e) => e.id === movedId)
  const prev = newIdx > 0 ? entries.value[newIdx - 1] : undefined
  const next = newIdx < entries.value.length - 1 ? entries.value[newIdx + 1] : undefined
  const prop = orderProperty.value
  const newOrder = computeNewOrder({
    prevOrder: extractFiniteNumber(prev?.meta?.[prop]),
    nextOrder: extractFiniteNumber(next?.meta?.[prop]),
  })
  if (newOrder === undefined) {
    // Midpoint collapsed; submit the arithmetic midpoint anyway and let
    // the backend's renumber-on-collapse rewrite to dense ordinals.
    const a = extractFiniteNumber(prev?.meta?.[prop])
    const b = extractFiniteNumber(next?.meta?.[prop])
    if (a === undefined || b === undefined) return
    updateProperty(movedId, prop, a + (b - a) / 2)
    return
  }
  updateProperty(movedId, prop, newOrder)
}

function onDragEnd() {
  draggedId.value = null
  dragOverId.value = null
}
</script>

<template>
  <div class="relation-cards">
    <FieldLabelRow :hint="field.hint" :label="relationLabel">
      <label class="section-label">
        {{ relationLabel }}
        <span v-if="hasPendingChanges" class="pending-badge">{{ t('form.relation.unsaved') }}</span>
      </label>
    </FieldLabelRow>
    <MarkdownHelp v-if="help" class="field-help" :text="help" />

    <div v-if="error" class="error-message">{{ error }}</div>

    <div v-if="loading" class="loading-indicator">{{ t('form.relation.loading') }}</div>

    <!-- Relation cards -->
    <div v-else-if="entries.length" class="cards-list">
      <div
        v-for="entry in entries"
        :key="entry.id"
        class="relation-card"
        :data-entity-id="refBareId(entry.id)"
        :class="{
          'card-added': entryStatus(entry.id) === 'added',
          'card-updated': entryStatus(entry.id) === 'updated',
          'card-orderable': isOrderable,
          'card-dragging': draggedId === entry.id,
          'card-drag-over': dragOverId === entry.id,
        }"
        :draggable="isOrderable"
        @dragstart="onDragStart($event, entry.id)"
        @dragover="onDragOver($event, entry.id)"
        @dragleave="onDragLeave(entry.id)"
        @drop="onDrop($event, entry.id)"
        @dragend="onDragEnd"
      >
        <div class="card-header">
          <span
            v-if="isOrderable"
            class="drag-handle"
            :title="t('form.relation.dragToReorder')"
            aria-hidden="true"
            >⋮⋮</span
          >
          <div class="card-identity">
            <RouterLink
              v-if="entityTarget(entry.id)"
              class="entity-title"
              :to="entityTarget(entry.id)!"
              draggable="false"
            >
              {{ getEntityTitle(entry.id) }}
            </RouterLink>
            <span v-else class="entity-title">{{ getEntityTitle(entry.id) }}</span>
            <span class="entity-meta">
              <span v-if="entryTypeLabel(entry)" class="entity-type">{{
                entryTypeLabel(entry)
              }}</span>
              <span v-if="entry.face" class="entry-face">{{ entryFaceLabel(entry) }}</span>
            </span>
          </div>
          <button
            v-if="!isIncoming"
            type="button"
            class="history-btn"
            :title="t('form.relation.history')"
            @click="openRelationHistory(entry.id)"
          >
            {{ t('editor.toolbar.history') }}
          </button>
          <span
            v-if="entry.editable === false"
            class="lock"
            :title="t('form.relation.faceLocked')"
            :aria-label="t('form.relation.readOnly')"
            >🔒</span
          >
          <button
            v-else-if="canRemove"
            type="button"
            class="remove-btn"
            :title="t('form.relation.remove')"
            @click="removeRelation(entry.id)"
          >
            &times;
          </button>
        </div>

        <!-- Property fields - always editable, no click-to-edit -->
        <div v-if="fieldProperties.length" class="card-properties">
          <div v-for="prop in fieldProperties" :key="prop.property" class="card-property">
            <span class="prop-label">{{ prop.label || prop.property }}</span>

            <!-- Enum select (SlimSelect) -->
            <SlimSelect
              v-if="isEnum(prop.property)"
              :key="`${entry.id}-${prop.property}`"
              :model-value="String(entry.meta?.[prop.property] || '')"
              :data="slimSelectData(prop.property)"
              :settings="slimSettings"
              :disabled="entry.editable === false || isMetaFieldDisabled(prop.property)"
              @update:model-value="handleSlimUpdate(entry.id, prop.property, $event)"
            />

            <!-- Boolean checkbox -->
            <CheckboxWidget
              v-else-if="isBoolean(prop.property)"
              :model-value="!!entry.meta?.[prop.property]"
              mode="edit"
              :property-name="prop.property"
              :disabled="entry.editable === false || isMetaFieldDisabled(prop.property)"
              @update:model-value="updateProperty(entry.id, prop.property, $event)"
            />

            <!-- Date / text / number input -->
            <input
              v-else
              :value="entry.meta?.[prop.property] ?? ''"
              :type="getInputType(prop.property)"
              class="inline-edit"
              :disabled="entry.editable === false || isMetaFieldDisabled(prop.property)"
              @input="
                updateProperty(entry.id, prop.property, ($event.target as HTMLInputElement).value)
              "
            />
          </div>
        </div>
      </div>
    </div>

    <!-- Empty state -->
    <div v-else-if="!loading" class="empty-state">
      {{ t('form.relation.empty', { relation: relationLabel }) }}
    </div>

    <!-- Add relation -->
    <div v-if="showAddSearch" class="add-section">
      <div v-if="!selectedTarget" class="search-wrapper">
        <input
          v-model="searchQuery"
          type="text"
          :placeholder="t('form.relation.searchPlaceholder', { types: targetTypes.join(', ') })"
          class="search-input"
        />
        <RlSpinner
          v-if="searching"
          class="search-spinner"
          :size="16"
          :label="t('form.relation.searching')"
        />

        <div v-if="searchResults.length" class="search-results">
          <div
            v-for="entity in searchResults.slice(0, 10)"
            :key="entity.id"
            class="search-result"
            @click="selectTarget(entity)"
          >
            <span class="result-id">{{ entity.id }}</span>
            <span class="result-title">{{ entityDisplayTitle(entity) }}</span>
            <span class="result-type">{{ entity.type }}</span>
          </div>
        </div>

        <div v-else-if="searchQuery && !searching" class="search-empty">
          {{ refusedReason || t('form.relation.noMatches') }}
        </div>

        <!-- Create a target that doesn't exist yet (TKT-OMUD56). -->
        <div v-if="inlineCreateTargets.length > 0" class="inline-create-actions">
          <button
            v-for="target in inlineCreateTargets"
            :key="target.entityType"
            type="button"
            class="add-new-btn"
            @click="openCreateModal(target)"
          >
            {{ t('form.relation.newButton', { type: target.label }) }}
          </button>
        </div>
      </div>

      <!-- Property form for new relation -->
      <div v-if="selectedTarget" class="new-relation-form">
        <!-- The inline-created entity already exists independently of this
             link. Say so, or cancelling here looks like it was never created
             (RR-3UOH1I). -->
        <I18nT
          v-if="justCreated"
          keypath="form.relation.createdNotice"
          tag="p"
          class="created-notice"
          role="status"
        >
          <template #id>
            <strong>{{ justCreated }}</strong>
          </template>
        </I18nT>
        <div class="selected-target">
          <I18nT keypath="form.relation.linkingTo" tag="span">
            <template #id>
              <strong>{{ selectedTarget.id }}</strong>
            </template>
          </I18nT>
          {{
            entityDisplayTitle(selectedTarget) !== selectedTarget.id
              ? `- ${entityDisplayTitle(selectedTarget)}`
              : ''
          }}
        </div>

        <div v-if="fieldProperties.length" class="new-meta-fields">
          <div v-for="prop in fieldProperties" :key="prop.property" class="form-field">
            <label>
              {{ prop.label || prop.property }}
              <span v-if="prop.required" class="required">*</span>
            </label>

            <SlimSelect
              v-if="isEnum(prop.property)"
              :key="`new-${prop.property}`"
              :model-value="String(newMeta[prop.property] || '')"
              :data="slimSelectData(prop.property)"
              :settings="slimSettings"
              @update:model-value="
                (v: string | string[]) => {
                  newMeta[prop.property] = Array.isArray(v) ? v[0] || '' : v
                }
              "
            />

            <!-- newMeta seeds every property to '' (see resetNewMeta), which the
                 widget reads as unchecked and replaces with a real boolean on
                 first toggle — same as the native v-model this replaced. -->
            <CheckboxWidget
              v-else-if="isBoolean(prop.property)"
              v-model="newMeta[prop.property]"
              mode="edit"
              :property-name="prop.property"
            />

            <input
              v-else
              v-model="newMeta[prop.property]"
              :type="getInputType(prop.property)"
              :required="prop.required"
            />
          </div>
        </div>

        <div class="new-relation-actions">
          <RlButton variant="secondary" @click="cancelAdd">{{ t('common.cancel') }}</RlButton>
          <RlButton variant="primary" :disabled="!canLink" @click="addRelation">
            {{ t('form.relation.link') }}
          </RlButton>
        </div>
      </div>

      <RlButton v-if="!selectedTarget" variant="secondary" class="cancel-search" @click="cancelAdd">
        {{ t('common.cancel') }}
      </RlButton>

      <InlineCreateFormModal
        v-if="createFormId"
        :show="showCreateModal"
        :form-id="createFormId"
        :entity-type="createTargetType"
        @close="closeCreateModal"
        @created="handleInlineCreated"
      />
    </div>

    <button
      v-if="!showAddSearch && canCreate"
      type="button"
      class="add-btn"
      @click="showAddSearch = true"
    >
      {{ t('form.relation.addButton', { relation: relationLabel }) }}
    </button>
  </div>
</template>

<style scoped>
.relation-cards {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.field-help {
  font-size: 13px;
  color: var(--rl-color-text-muted);
  margin: 0;
}

.section-label {
  font-size: 14px;
  font-weight: 500;
  color: var(--rl-color-text);
  display: flex;
  align-items: center;
  gap: 8px;
}

.pending-badge {
  font-size: 11px;
  font-weight: 500;
  color: var(--rl-color-status-amber, #f59e0b);
  background: rgba(245, 158, 11, 0.1);
  padding: 1px 6px;
  border-radius: 3px;
}

.cards-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.relation-card {
  border: 1px solid var(--rl-color-border);
  border-radius: 6px;
  padding: 12px;
  background: var(--rl-color-bg-raised);
  transition:
    border-color 0.15s,
    background 0.15s;
}

.entry-face {
  font-size: 11px;
  color: var(--rl-color-text-muted);
  border: 1px solid var(--rl-color-border);
  border-radius: 3px;
  padding: 0 4px;
}

.lock {
  font-size: 12px;
}

.relation-card.card-added {
  border-color: var(--rl-color-status-green, #22c55e);
  background: rgba(34, 197, 94, 0.03);
}

.relation-card.card-updated {
  border-color: var(--rl-color-status-amber, #f59e0b);
  background: rgba(245, 158, 11, 0.03);
}

.relation-card.card-orderable {
  cursor: grab;
}

.relation-card.card-orderable:active {
  cursor: grabbing;
}

.relation-card.card-dragging {
  opacity: 0.5;
}

/* A drop-target highlight, NOT a focus ring — so it deliberately does not use
   --rl-color-focus. It was authored at 25% alpha (heavier than the 0.1 focus
   rings), and the TKT-FRING7 sweep briefly converted it because it matched the
   same rgba literal, which made a pointer-drag state render as "focused". It
   keeps its own translucent weight, derived from the accent so it still
   follows the theme. */
.relation-card.card-drag-over {
  border-color: var(--rl-color-accent, #6366f1);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--rl-color-accent) 25%, transparent);
}

.drag-handle {
  color: var(--rl-color-text-muted);
  font-size: 16px;
  line-height: 1;
  cursor: grab;
  user-select: none;
  padding-right: 4px;
}

.relation-card.card-orderable .drag-handle:active {
  cursor: grabbing;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.card-identity {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 2px;
  flex: 1 1 auto;
  min-width: 0;
}

.entity-title {
  display: block;
  width: 100%;
  font-size: 14px;
  color: var(--rl-color-text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  text-decoration: none;
  cursor: pointer;
}

.entity-meta {
  display: flex;
  align-items: center;
  gap: 6px;
}

.entity-type {
  font-size: 12px;
  color: var(--rl-color-text-muted);
}

.entity-title:hover {
  text-decoration: underline;
}

.remove-btn {
  background: none;
  border: none;
  color: var(--rl-color-text-muted);
  font-size: 20px;
  cursor: pointer;
  padding: 0 4px;
  line-height: 1;
  flex-shrink: 0;
}

.remove-btn:hover {
  color: var(--rl-color-danger, #ef4444);
}

.history-btn {
  background: none;
  border: 1px solid var(--rl-color-border);
  color: var(--rl-color-text-muted);
  font-size: 0.72em;
  cursor: pointer;
  padding: 2px 8px;
  border-radius: 4px;
  line-height: 1.4;
  flex-shrink: 0;
}

.history-btn:hover {
  color: var(--rl-color-text);
  border-color: var(--rl-color-accent, var(--rl-color-text));
}

.card-properties {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 10px;
  padding-top: 10px;
  border-top: 1px solid var(--rl-color-border);
  align-items: center;
}

.card-property {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
}

.prop-label {
  color: var(--rl-color-text-muted);
  white-space: nowrap;
}

.inline-edit,
.inline-select {
  padding: 4px 8px;
  border: 1px solid var(--rl-color-border);
  border-radius: 4px;
  font-size: 13px;
  background: var(--rl-color-bg-raised);
  color: var(--rl-color-text);
  min-width: 100px;
  transition: border-color 0.15s;
}

.inline-select {
  cursor: pointer;
  padding-right: 24px;
}

.inline-edit:focus,
.inline-select:focus {
  outline: none;
  border-color: var(--rl-color-accent, #6366f1);
  box-shadow:
    0 0 0 2px var(--rl-color-bg),
    0 0 0 4px var(--rl-color-focus);
}

/* The `.inline-edit-checkbox` rules that used to live here are gone: both
   boolean inputs in this file now render through CheckboxWidget, which owns
   the styling. They were a hand-rolled duplicate of the widget's own CSS and
   had already drifted from it (off-centre tick, hardcoded focus-ring colour).
   Add nothing back here — style the widget instead. */

.empty-state {
  padding: 16px;
  text-align: center;
  color: var(--rl-color-text-muted);
  font-size: 14px;
  border: 1px dashed var(--rl-color-border);
  border-radius: 6px;
}

/* Add section */
.add-section {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.search-wrapper {
  position: relative;
}

.search-input {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid var(--rl-color-border);
  border-radius: 6px;
  font-size: 14px;
  background: var(--rl-color-bg-raised);
  color: var(--rl-color-text);
  box-sizing: border-box;
}

.search-input:focus {
  outline: none;
  border-color: var(--rl-color-accent, #6366f1);
  box-shadow:
    0 0 0 2px var(--rl-color-bg),
    0 0 0 4px var(--rl-color-focus);
}

/* RlSpinner owns the glyph, the animation and its reduced-motion fallback;
   only the placement inside the search field is ours. It animates an inner
   element rather than itself, so `transform` is free here for the centring —
   the negative-margin workaround this rule used to need is gone. */
.search-spinner {
  position: absolute;
  right: 12px;
  top: 50%;
  transform: translateY(-50%);
  color: var(--rl-color-accent);
}

.search-results {
  position: absolute;
  top: 100%;
  left: 0;
  right: 0;
  background: var(--rl-color-bg-raised);
  border: 1px solid var(--rl-color-border);
  border-radius: 6px;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.1);
  margin-top: 4px;
  max-height: 240px;
  overflow-y: auto;
  z-index: 100;
}

.search-result {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  cursor: pointer;
  transition: background 0.15s;
}

.search-result:hover {
  background: var(--rl-color-bg-hover, rgba(99, 102, 241, 0.05));
}

.result-id {
  font-family: monospace;
  font-size: 12px;
  color: var(--rl-color-text-muted);
  white-space: nowrap;
}

.result-title {
  flex: 1;
  font-size: 14px;
  color: var(--rl-color-text);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.result-type {
  font-size: 11px;
  text-transform: uppercase;
  color: var(--rl-color-text-muted);
  background: var(--rl-color-border);
  padding: 2px 6px;
  border-radius: 3px;
  white-space: nowrap;
}

.search-empty {
  padding: 12px;
  text-align: center;
  color: var(--rl-color-text-muted);
  font-size: 13px;
}

.cancel-search {
  align-self: flex-start;
}

/* New relation form */
.new-relation-form {
  border: 1px solid var(--rl-color-border);
  border-radius: 6px;
  padding: 12px;
  background: var(--rl-color-bg-raised);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.selected-target {
  font-size: 14px;
  color: var(--rl-color-text);
}

.selected-target strong {
  font-family: monospace;
  color: var(--rl-color-accent, #6366f1);
}

.new-meta-fields {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.form-field {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.form-field label {
  font-size: 13px;
  font-weight: 500;
  color: var(--rl-color-text);
}

.form-field input[type='text'],
.form-field input[type='number'],
.form-field input[type='date'],
.form-field select {
  padding: 8px 10px;
  border: 1px solid var(--rl-color-border);
  border-radius: 6px;
  font-size: 14px;
  background: var(--rl-color-bg-raised);
  color: var(--rl-color-text);
}

.form-field input:focus,
.form-field select:focus {
  outline: none;
  border-color: var(--rl-color-accent, #6366f1);
  box-shadow:
    0 0 0 2px var(--rl-color-bg),
    0 0 0 4px var(--rl-color-focus);
}

.required {
  color: var(--rl-color-danger, #ef4444);
  margin-left: 2px;
}

.new-relation-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

/* Inline create (TKT-OMUD56) */
.inline-create-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 8px;
  padding-top: 8px;
  border-top: 1px solid var(--rl-color-border);
}

.add-new-btn {
  padding: 6px 10px;
  background: none;
  border: 1px dashed var(--rl-color-border);
  border-radius: 6px;
  color: var(--rl-color-accent, #6366f1);
  font-size: 13px;
  cursor: pointer;
}

.add-new-btn:hover {
  background: var(--rl-color-bg-hover);
}

.created-notice {
  margin: 0 0 8px;
  padding: 6px 10px;
  border-radius: 6px;
  background: var(--rl-color-bg-hover);
  color: var(--rl-color-text-muted);
  font-size: 13px;
}

/* Buttons */
.add-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 8px 12px;
  background: var(--rl-color-bg-hover);
  border: 1px dashed var(--rl-color-border);
  border-radius: 6px;
  color: var(--rl-color-accent, #6366f1);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: all 0.15s;
}

.add-btn:hover {
  background: var(--rl-color-accent, #6366f1);
  border-color: var(--rl-color-accent, #6366f1);
  color: white;
}

.loading-indicator {
  padding: 12px;
  text-align: center;
  color: var(--rl-color-text-muted);
  font-size: 13px;
}

/* A surface tint behind error text — stays translucent, so it derives from
   --rl-color-danger directly rather than using the opaque --rl-color-error-ring token. */
.error-message {
  padding: 10px 12px;
  background: color-mix(in srgb, var(--rl-color-danger) 10%, transparent);
  border: 1px solid var(--rl-color-danger, #ef4444);
  border-radius: 6px;
  color: var(--rl-color-danger, #ef4444);
  font-size: 14px;
}

@media (max-width: 768px) {
  .card-properties {
    flex-direction: column;
    align-items: stretch;
  }

  .card-property {
    flex-direction: column;
    align-items: stretch;
    gap: 4px;
  }

  .prop-label {
    font-size: 12px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.3px;
  }

  .inline-edit,
  .inline-select {
    width: 100%;
    min-width: 0;
  }
}
</style>

<style>
/* SlimSelect dark mode overrides (unscoped — .ss-content is portaled to body) */
.relation-cards .ss-main {
  border: 1px solid var(--rl-color-border, #e2e8f0);
  border-radius: 4px;
  min-height: 30px;
  font-size: 13px;
  background: var(--rl-color-bg-raised);
  color: var(--rl-color-text);
}

.relation-cards .ss-main:focus-within {
  border-color: var(--rl-color-accent, #6366f1);
  box-shadow:
    0 0 0 2px var(--rl-color-bg),
    0 0 0 4px var(--rl-color-focus);
}

/* .ss-content is portaled to <body>, so we need !important */
.ss-content {
  border: 1px solid var(--rl-color-border, #e2e8f0) !important;
  border-radius: 6px !important;
  box-shadow: 0 4px 12px rgba(0, 0, 0, 0.1) !important;
  background: var(--rl-color-bg-raised) !important;
}

.ss-content .ss-option {
  color: var(--rl-color-text);
}

.ss-content .ss-option.ss-highlighted {
  background: var(--rl-color-bg-hover);
}

.ss-content .ss-option.ss-selected {
  background: color-mix(in srgb, var(--rl-color-accent) 20%, transparent);
  color: var(--rl-color-accent);
}

.ss-content .ss-search input {
  background: var(--rl-color-bg-raised);
  color: var(--rl-color-text);
}
</style>
