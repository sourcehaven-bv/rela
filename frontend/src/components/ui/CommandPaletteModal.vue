<script setup lang="ts">
/**
 * Quick-jump command palette.
 *
 * Cmd/Ctrl+K opens this from anywhere in the SPA. Type a few characters of an
 * entity title or ID, ArrowUp/ArrowDown to highlight, Enter to navigate. Esc
 * or backdrop click closes. Mirrors ConfirmModal's focus-restore lifecycle
 * and registers with the shared modal stack so list-shortcut handlers stand
 * down while it's open.
 *
 * Escape uses stopPropagation() — without it the global useKeyboardShortcuts
 * Escape branch fires next and may invoke router.back() on form pages.
 *
 * Tab and Shift+Tab are preventDefault'd on the dialog so focus cannot escape
 * behind the overlay (we don't have a generic useFocusTrap composable yet).
 */
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { searchEntities } from '@/api'
import { SEARCH_DEBOUNCE_MS } from '@/utils/searchTiming'
import { entityDisplayTitle } from '@/utils/entityDisplay'
import { useSchemaStore } from '@/stores'
import { useModalStack } from '@/composables/modalStack'
import { isCancelledFetch, refusedSearchReason } from '@/api/errors'
import { useWorld } from '@/composables/useWorld'
import { ownedEntityHref } from '@/utils/entityRoute'
import { shouldDeferToBrowser } from '@/utils/openIntent'
import type { Entity } from '@/types'
import RlSpinner from 'rela-components/components/common/RlSpinner.vue'

// Shared with the other search boxes; see searchTiming.ts.
const DEBOUNCE_MS = SEARCH_DEBOUNCE_MS
// Minimum characters before we hit /_search. 1-letter queries return
// thousands of unrelated results in any non-trivial project.
const MIN_QUERY_LEN = 2
// Cap rendered options. Also sent as `limit`, so the server returns only
// these rows.
const MAX_RESULTS = 50

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const router = useRouter()
const schemaStore = useSchemaStore()

const query = ref('')
const results = ref<Entity[]>([])
const highlightedIndex = ref(0)
const loading = ref(false)
const errorMsg = ref('')

const inputRef = ref<HTMLInputElement | null>(null)
const previouslyFocused = ref<HTMLElement | null>(null)

// 8-char random suffix so multiple Teleport-mounted listboxes don't collide.
const listboxId = `cmdk-listbox-${Math.random().toString(36).slice(2, 10)}`
const optionId = (entity: Entity) => `cmdk-option-${entity.id}`

const activeDescendant = computed(() => {
  const r = results.value[highlightedIndex.value]
  return r ? optionId(r) : undefined
})

useModalStack(computed(() => props.open))

let abort: AbortController | null = null
let debounceTimer: ReturnType<typeof setTimeout> | null = null

function cancelInflight(): void {
  if (debounceTimer) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  abort?.abort()
  abort = null
}

watch(query, (q) => {
  cancelInflight()
  const trimmed = q.trim()
  if (trimmed.length < MIN_QUERY_LEN) {
    results.value = []
    loading.value = false
    errorMsg.value = ''
    highlightedIndex.value = 0
    return
  }
  debounceTimer = setTimeout(() => {
    void runSearch(trimmed)
  }, DEBOUNCE_MS)
})

const { worldParam } = useWorld()

async function runSearch(q: string): Promise<void> {
  abort = new AbortController()
  loading.value = true
  try {
    const resp = await searchEntities(q, {
      signal: abort.signal,
      world: worldParam.value,
      limit: MAX_RESULTS,
    })
    // Replace results only on success — keep stale results visible until
    // the new ones arrive, to avoid flicker.
    results.value = resp.data.slice(0, MAX_RESULTS)
    errorMsg.value = ''
    highlightedIndex.value = 0
  } catch (err: unknown) {
    if (isCancelledFetch(err)) return
    errorMsg.value = refusedSearchReason(err) || t('palette.failed')
  } finally {
    loading.value = false
  }
}

watch(
  () => props.open,
  (isOpen, wasOpen) => {
    if (isOpen && !wasOpen) {
      query.value = ''
      results.value = []
      highlightedIndex.value = 0
      errorMsg.value = ''
      loading.value = false
      previouslyFocused.value = (document.activeElement as HTMLElement) ?? null
      // Sync flush means the v-if has already swapped — wait one tick for
      // the input ref to be populated, then focus it.
      void nextTick(() => inputRef.value?.focus())
    } else if (!isOpen && wasOpen) {
      cancelInflight()
      const prev = previouslyFocused.value
      previouslyFocused.value = null
      if (prev?.isConnected) {
        prev.focus()
      }
    }
  },
  // flush: 'sync' so a rapid open: true → false → true sequence sees both
  // transitions instead of the post-flush watcher coalescing to the latest.
  { immediate: true, flush: 'sync' }
)

// Cleans up after teardown when the component unmounts while still open
// (HMR, route-mounted variants, etc.). The watcher above only fires its
// cleanup on an open→closed transition; without this hook a pending timer
// or fetch would outlive the component.
onBeforeUnmount(() => {
  cancelInflight()
  previouslyFocused.value = null
})

function entityLabel(entity: Entity): string {
  return entityDisplayTitle(entity)
}

function entityTypeLabel(type: string): string {
  if (!type) return t('palette.unknownType')
  return schemaStore.entityTypes.get(type)?.label || type
}

// An owned entity (TKT-QO14GB) opens on its owner's page, anchored at it.
//
// A modifier/middle click is the browser's to handle: it opens a tab from the
// anchor's own href, and the palette deliberately STAYS OPEN so the user can
// collect several entities into tabs without reopening it each time.
function selectEntity(entity: Entity, event?: MouseEvent): void {
  if (event && shouldDeferToBrowser(event)) return
  const href = ownedEntityHref(entity)
  if (!href) return
  router.push(href)
  emit('close')
}

function handleOverlayClick(e: MouseEvent): void {
  if (e.target === e.currentTarget) {
    emit('close')
  }
}

function moveHighlight(delta: number): void {
  const len = results.value.length
  if (len === 0) {
    highlightedIndex.value = 0
    return
  }
  highlightedIndex.value = (highlightedIndex.value + delta + len) % len
  scrollHighlightedIntoView()
}

// Keep the highlighted option in view as the user arrow-keys through long
// result lists. `block: 'nearest'` no-ops when the option is already visible,
// so the listbox doesn't jiggle on every move — only on actual overshoot.
// Called from keyboard handlers only; mouseenter sets highlightedIndex
// directly without scrolling so hovering doesn't fight with the user's mouse.
function scrollHighlightedIntoView(): void {
  void nextTick(() => {
    const entity = results.value[highlightedIndex.value]
    if (!entity) return
    document.getElementById(optionId(entity))?.scrollIntoView({ block: 'nearest' })
  })
}

function handleKeydown(e: KeyboardEvent): void {
  switch (e.key) {
    case 'Escape':
      // Block the global useKeyboardShortcuts Escape branch from firing
      // (would otherwise call router.back() on form routes).
      e.stopPropagation()
      emit('close')
      return
    case 'Enter': {
      const selected = results.value[highlightedIndex.value]
      if (selected) {
        e.preventDefault()
        selectEntity(selected)
      }
      return
    }
    case 'ArrowDown':
      e.preventDefault()
      moveHighlight(1)
      return
    case 'ArrowUp':
      e.preventDefault()
      moveHighlight(-1)
      return
    case 'Tab':
      // Pin focus on the input. The palette has only one focusable element
      // today, so a real focus trap would be overkill; preventDefault keeps
      // focus from leaking behind the overlay. When more controls are added
      // (clear button, filter chips), swap this for a proper focus trap.
      e.preventDefault()
      return
  }
}

const showEmptyHint = computed(
  () =>
    query.value.trim().length < MIN_QUERY_LEN &&
    results.value.length === 0 &&
    !loading.value
)
const showNoMatches = computed(
  () =>
    query.value.trim().length >= MIN_QUERY_LEN &&
    !loading.value &&
    results.value.length === 0 &&
    !errorMsg.value
)
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="cmdk-overlay"
      role="dialog"
      aria-modal="true"
      :aria-label="t('palette.label')"
      @click="handleOverlayClick"
      @keydown="handleKeydown"
    >
      <div class="cmdk-modal">
        <div class="cmdk-input-wrap">
          <input
            ref="inputRef"
            v-model="query"
            type="text"
            class="cmdk-input"
            :placeholder="t('palette.placeholder')"
            autocomplete="off"
            spellcheck="false"
            role="combobox"
            aria-autocomplete="list"
            :aria-controls="listboxId"
            :aria-expanded="results.length > 0"
            :aria-activedescendant="activeDescendant"
          />
          <!--
            Silenced deliberately. RlSpinner is role="status", and this sits in
            a combobox that announces its own results — a live region firing on
            every keystroke would talk over the listbox.
          -->
          <RlSpinner v-if="loading" class="cmdk-spinner" :size="16" aria-hidden="true" />
        </div>

        <div v-if="showEmptyHint" class="cmdk-hint">{{ t('palette.hint') }}</div>
        <div v-else-if="errorMsg" class="cmdk-hint cmdk-error">{{ errorMsg }}</div>
        <div v-else-if="showNoMatches" class="cmdk-hint">{{ t('palette.noMatches') }}</div>

        <ul
          v-if="results.length > 0"
          :id="listboxId"
          class="cmdk-results"
          role="listbox"
        >
          <li
            v-for="(entity, idx) in results"
            :id="optionId(entity)"
            :key="entity.id"
            class="cmdk-option"
            :class="{ 'cmdk-option-active': idx === highlightedIndex }"
            role="option"
            :aria-selected="idx === highlightedIndex"
            @mouseenter="highlightedIndex = idx"
          >
            <!-- The option's content renders in BOTH branches. Guarding only
                 the link would leave an entity with no resolvable route as an
                 empty, zero-height <li role="option">: invisible to the eye,
                 still counted by the arrow-key highlight, and nameless to a
                 screen reader. -->
            <RouterLink
              v-if="ownedEntityHref(entity)"
              class="cmdk-option-link"
              :to="ownedEntityHref(entity)"
              tabindex="-1"
              @click="selectEntity(entity, $event)"
            >
              <span class="cmdk-type">{{ entityTypeLabel(entity.type) }}</span>
              <span class="cmdk-title"
                >{{ entityLabel(entity)
                }}<span v-if="entity._owner" class="cmdk-owner">{{ t('palette.inOwner', { title: entity._owner.title }) }}</span></span
              >
              <span class="cmdk-id">{{ entity.id }}</span>
            </RouterLink>
            <span v-else class="cmdk-option-link">
              <span class="cmdk-type">{{ entityTypeLabel(entity.type) }}</span>
              <span class="cmdk-title">{{ entityLabel(entity) }}</span>
              <span class="cmdk-id">{{ entity.id }}</span>
            </span>
          </li>
        </ul>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.cmdk-overlay {
  position: fixed;
  inset: 0;
  background: rgba(0, 0, 0, 0.5);
  display: flex;
  align-items: flex-start;
  justify-content: center;
  padding-top: 12vh;
  z-index: 1000;
}

.cmdk-modal {
  background: var(--rl-color-bg-raised);
  border-radius: 12px;
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.25);
  width: 90%;
  max-width: 640px;
  max-height: 70vh;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

.cmdk-input-wrap {
  position: relative;
  border-bottom: 1px solid var(--rl-color-border);
}

.cmdk-input {
  width: 100%;
  padding: 16px 44px 16px 18px;
  border: none;
  outline: none;
  background: transparent;
  color: var(--rl-color-text);
  font-size: 16px;
  font-family: inherit;
}

/* RlSpinner owns the glyph, the animation and its reduced-motion fallback;
   only the placement inside the search field is ours. It animates an inner
   element, so this transform no longer has to be restated in a keyframe. */
.cmdk-spinner {
  position: absolute;
  top: 50%;
  right: 16px;
  transform: translateY(-50%);
  color: var(--rl-color-accent);
}

.cmdk-hint {
  padding: 24px 18px;
  color: var(--rl-color-text-muted);
  font-size: 14px;
  text-align: center;
}

.cmdk-error {
  color: var(--rl-color-danger);
}

.cmdk-results {
  list-style: none;
  margin: 0;
  padding: 4px 0;
  overflow-y: auto;
  max-height: calc(70vh - 60px);
}

.cmdk-option {
  cursor: pointer;
  font-size: 14px;
}

/* Padding lives on the link, not the <li>, so the whole option row is inside
   the anchor's hit area (and its href) rather than only the text. */
.cmdk-option-link {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 10px 18px;
  color: inherit;
  text-decoration: none;
}

.cmdk-option-active {
  background: var(--rl-color-bg-hover);
}

.cmdk-type {
  font-size: 11px;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  padding: 2px 8px;
  background: var(--rl-color-bg-hover);
  color: var(--rl-color-text-muted);
  border-radius: 4px;
  font-weight: 500;
  flex-shrink: 0;
}

.cmdk-option-active .cmdk-type {
  background: var(--rl-color-bg-raised);
}

.cmdk-title {
  flex: 1;
  color: var(--rl-color-text);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.cmdk-owner {
  margin-left: 6px;
  font-size: 12px;
  color: var(--rl-color-text-muted);
}

.cmdk-id {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 12px;
  color: var(--rl-color-text-muted);
  flex-shrink: 0;
}
</style>
