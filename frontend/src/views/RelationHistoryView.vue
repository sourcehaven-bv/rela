<script setup lang="ts">
import { intlLocale } from '@/i18n/locale'
import { useI18n } from 'vue-i18n'
import { ref, computed, onMounted } from 'vue'
import { usePageTitle } from '@/composables/useDocumentTitle'
import { RouterLink, useRoute } from 'vue-router'
import RlButton from 'rela-components/components/common/RlButton.vue'
import RlRenderedDiff from 'rela-components/components/doc/RlRenderedDiff.vue'
import { hasChanges } from 'rela-components/components/doc/renderedDiff'
import RlEmptyState from 'rela-components/components/feedback/RlEmptyState.vue'
import RlStatusRegion from 'rela-components/components/feedback/RlStatusRegion.vue'
import { useUIStore } from '@/stores'
import { getErrorMessage, ApiError } from '@/api/errors'
import {
  listRelationVersions,
  getRelationVersion,
  restoreRelationVersion,
  type RelationVersionMeta,
} from '@/api/history'
import { propertyDiff, versionOpLabel as opLabel, type PropertyChange } from '@/utils/lineDiff'
import { useVersionSelectionSync, type Side } from '@/composables/useVersionSelectionSync'

const { t } = useI18n()
usePageTitle(() => t('history.relationTitle'))
const route = useRoute()
const uiStore = useUIStore()

// A relation is addressed by fromType/from/relType/to (fromType lets the read
// gate evaluate the source entity's per-type verdict).
const fromType = computed(() => String(route.params.fromType))
const from = computed(() => String(route.params.from))
const relType = computed(() => String(route.params.relType))
const to = computed(() => String(route.params.to))

const loading = ref(true)
const unsupported = ref(false)
const error = ref('')
const versions = ref<RelationVersionMeta[]>([])

// A comparison side is a version ordinal or 'current' (the live relation, taken
// from the newest snapshot since relations have no separate live-fetch endpoint
// here — the newest version reflects the current settled state). The pair is
// mirrored into `?base=`/`?target=` so a diff can be linked to; the URL token
// stays `current` here even though this view LABELS it "latest", so a history
// link reads the same for entities and relations.
const {
  base: baseSel,
  target: targetSel,
  seedFromUrl,
  resetToDefaults,
  select,
  swap: swapSides,
  publish: publishSelection,
} = useVersionSelectionSync({
  validVersions: () => versions.value.map((m) => m.version),
  // Default: second-newest → newest, i.e. "what the most recent edit changed".
  defaults: () => defaultSelection(),
  onChange: () => void recompute(),
})

// Extracted so load() can reset to the same defaults after a restore.
//
// The target is the `current` SENTINEL rather than the newest ordinal, so the
// published default link stays live-relative and keeps meaning "what the most
// recent edit changed" as new versions land — matching HistoryView, whose
// default is likewise `→ current`. Pinning the ordinal here would make an
// otherwise-identical shared link freeze for relations but not for entities.
function defaultSelection(): { base: Side; target: Side } {
  if (versions.value.length < 2) return { base: 'current', target: 'current' }
  return { base: versions.value[versions.value.length - 2].version, target: 'current' }
}

// The two bodies, for the rendered diff.
const beforeContent = ref('')
const afterContent = ref('')
const propDiff = ref<PropertyChange[]>([])
const restoring = ref(false)

const selectedVersion = computed<number | null>(() =>
  typeof baseSel.value === 'number' ? baseSel.value : null
)

function sideLabel(s: Side): string {
  return s === 'current' ? t('history.latest') : `v${s}`
}

// Raw property name, never a derived label — DEC-6C1NAA.
function propertyLabel(name: string): string {
  return name
}

function displayValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '∅'
  if (Array.isArray(v)) return v.join(', ')
  if (typeof v === 'object') return JSON.stringify(v)
  return String(v)
}

// `fromUrl` re-reads `?base=`/`?target=` now that the version list is known and
// params can be validated against real ordinals. A reload after a RESTORE
// passes false: the version list has changed underneath, so re-seeding would
// resurrect a pair the user chose against the old list.
async function load(fromUrl = true) {
  loading.value = true
  error.value = ''
  try {
    versions.value = await listRelationVersions(fromType.value, from.value, relType.value, to.value)
    if (fromUrl) {
      seedFromUrl()
    } else {
      resetToDefaults()
    }
    if (versions.value.length) await recompute()
    // Publish the resolved pair so a bare URL becomes an explicit, shareable one
    // (and so a post-restore reset is reflected in the address bar). Runs even
    // with NO versions: that is exactly when the URL is most likely to carry a
    // stale ordinal, and leaving it there would let a bookmark re-apply it once
    // the sweep captures versions later.
    publishSelection()
  } catch (err) {
    if (err instanceof ApiError && err.status === 501) {
      unsupported.value = true
    } else {
      error.value = getErrorMessage(err, t('history.loadRelationFailed'))
    }
  } finally {
    loading.value = false
  }
}

// sideState resolves a comparison side to {content, properties}. 'current' maps
// to the newest version; any ordinal fetches that snapshot.
async function sideState(
  s: Side
): Promise<{ content: string; properties: Record<string, unknown> }> {
  const version = s === 'current' ? versions.value[versions.value.length - 1]?.version : s
  if (!version) return { content: '', properties: {} }
  const snap = await getRelationVersion(
    fromType.value,
    from.value,
    relType.value,
    to.value,
    version
  )
  return {
    content: snap.relation.content ?? '',
    properties: (snap.relation.meta ?? {}) as Record<string, unknown>,
  }
}

let recomputeSeq = 0
async function recompute() {
  const seq = ++recomputeSeq
  try {
    const [before, after] = await Promise.all([
      sideState(baseSel.value),
      sideState(targetSel.value),
    ])
    if (seq !== recomputeSeq) return
    beforeContent.value = before.content
    afterContent.value = after.content
    propDiff.value = propertyDiff(before.properties, after.properties)
  } catch (err) {
    if (seq !== recomputeSeq) return
    beforeContent.value = ''
    afterContent.value = ''
    propDiff.value = []
    uiStore.showToast('error', getErrorMessage(err, t('history.diffFailed')))
  }
}

function selectVersion(v: number) {
  select({ base: v })
}

// The dropdowns bind v-model directly, so `select` re-publishes the value the
// ref already holds; passing it explicitly keeps one write path for all four
// mutation sources (dropdown, timeline row, swap, external nav).
function onBaseChange() {
  select({ base: baseSel.value })
}

function onTargetChange() {
  select({ target: targetSel.value })
}

async function restore(v: number) {
  if (restoring.value) return
  restoring.value = true
  try {
    await restoreRelationVersion(fromType.value, from.value, relType.value, to.value, v)
    uiStore.showToast('success', t('history.restoredRelation', { v }))
    await load(false)
  } catch (err) {
    uiStore.showToast('error', getErrorMessage(err, t('history.restoreFailed')))
  } finally {
    restoring.value = false
  }
}

function principalLabel(m: RelationVersionMeta): string {
  const user = m.principal.user || t('history.unknownUser')
  return m.principal.tool ? `${user} · ${m.principal.tool}` : user
}

function formatWhen(iso: string): string {
  const d = new Date(iso)
  return isNaN(d.getTime()) ? iso : d.toLocaleString(intlLocale())
}

// Pure navigation, so it renders as a real link and supports cmd/middle-click.
const backTarget = computed(() => `/entity/${fromType.value}/${from.value}`)

const hasContentChanges = computed(() => hasChanges(beforeContent.value, afterContent.value))
const versionsNewestFirst = computed(() => [...versions.value].reverse())

onMounted(load)
</script>

<template>
  <div class="history-view">
    <div class="page-header">
      <div>
        <h2>{{ t('history.relationTitle') }}</h2>
        <p>
          {{ from }} <span class="rel-arrow">—{{ relType }}→</span> {{ to }}
        </p>
      </div>
      <RlButton :as="RouterLink" :to="backTarget" variant="secondary">
        {{ t('history.backToEntity') }}
      </RlButton>
    </div>

    <RlStatusRegion v-if="loading">{{ t('history.loadingRelation') }}</RlStatusRegion>
    <!-- `info`, not `error`: a build without the capability is not a failure. -->
    <RlStatusRegion v-else-if="unsupported" tone="info">
      {{ t('history.relationUnsupported') }}
    </RlStatusRegion>
    <RlStatusRegion v-else-if="error" tone="error">{{ error }}</RlStatusRegion>
    <RlEmptyState v-else-if="versions.length === 0" :title="t('history.empty')" icon="history" />

    <div v-else class="history-layout">
      <aside class="card timeline-card">
        <ul class="timeline">
          <li
            v-for="m in versions"
            :key="m.version"
            class="timeline-item"
            :class="{ selected: selectedVersion === m.version }"
            :data-version="m.version"
          >
            <button type="button" class="timeline-select" @click="selectVersion(m.version)">
              <span class="timeline-badge" :data-op="m.op">{{ opLabel(m.op) }}</span>
              <span class="timeline-ver">v{{ m.version }}</span>
              <span class="timeline-who">{{ principalLabel(m) }}</span>
              <span class="timeline-when">{{ formatWhen(m.created_at) }}</span>
              <span v-if="m.op === 'rename' && (m.prev_from || m.prev_to)" class="timeline-note">
                {{
                  t('history.was', { from: m.prev_from ?? '', type: m.type, to: m.prev_to ?? '' })
                }}
              </span>
              <span v-if="m.triggered_by" class="timeline-note">{{ m.triggered_by }}</span>
              <span
                v-if="m.proposed_by"
                class="timeline-note"
                data-testid="version-proposed-by"
                :title="m.proposed_by.changeset"
                >{{
                  t('history.proposedBy', { user: m.proposed_by.user || t('history.unknownUser') })
                }}</span
              >
            </button>
            <!--
              `loading` rather than `disabled`: a restore is an explicit action,
              so the button reports it on itself, and RlButton gates the label so
              a fast restore flashes nothing.
            -->
            <RlButton
              v-if="m.op !== 'delete'"
              variant="secondary"
              size="sm"
              :loading="restoring"
              :pending-label="t('history.restoring')"
              @click="restore(m.version)"
            >
              {{ t('history.restore') }}
            </RlButton>
          </li>
        </ul>
      </aside>

      <section class="card diff-card">
        <div class="compare-bar">
          <span class="compare-label">{{ t('history.compare') }}</span>
          <select v-model="baseSel" class="compare-select" @change="onBaseChange">
            <option value="current">{{ t('history.latest') }}</option>
            <option v-for="m in versionsNewestFirst" :key="m.version" :value="m.version">
              v{{ m.version }} · {{ opLabel(m.op) }}
            </option>
          </select>
          <RlButton
            variant="ghost"
            size="sm"
            class="compare-swap"
            :aria-label="t('history.swap')"
            :title="t('history.swap')"
            @click="swapSides"
          >
            ⇄
          </RlButton>
          <select v-model="targetSel" class="compare-select" @change="onTargetChange">
            <option value="current">{{ t('history.latest') }}</option>
            <option v-for="m in versionsNewestFirst" :key="m.version" :value="m.version">
              v{{ m.version }} · {{ opLabel(m.op) }}
            </option>
          </select>
        </div>
        <p class="compare-caption">
          {{ sideLabel(baseSel) }} <span class="diff-arrow">→</span> {{ sideLabel(targetSel) }}
        </p>

        <div v-if="propDiff.length" class="prop-diff">
          <div v-for="c in propDiff" :key="c.key" class="prop-row">
            <span class="prop-label">{{ propertyLabel(c.key) }}</span>
            <div class="prop-values">
              <template v-if="c.op === 'add'">
                <span class="prop-tag prop-tag--add">{{ t('history.added') }}</span>
                <span class="prop-val">{{ displayValue(c.after) }}</span>
              </template>
              <template v-else-if="c.op === 'del'">
                <span class="prop-tag prop-tag--del">{{ t('history.removed') }}</span>
                <span class="prop-val prop-val--old">{{ displayValue(c.before) }}</span>
              </template>
              <template v-else>
                <span class="prop-val prop-val--old">{{ displayValue(c.before) }}</span>
                <span class="prop-arrow">→</span>
                <span class="prop-val">{{ displayValue(c.after) }}</span>
              </template>
            </div>
          </div>
        </div>

        <div v-if="hasContentChanges" class="content-diff-block">
          <div class="content-diff-label">{{ t('history.content') }}</div>
          <RlRenderedDiff class="content-diff" :before="beforeContent" :after="afterContent" />
        </div>

        <RlStatusRegion v-if="!propDiff.length && !hasContentChanges" tone="info" size="sm">
          {{ baseSel === targetSel ? t('history.selectTwo') : t('history.identical') }}
        </RlStatusRegion>
      </section>
    </div>
  </div>
</template>

<style scoped>
.history-view {
  padding: 24px;
}

.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  margin-bottom: 20px;
}
.page-header h2 {
  margin: 0;
}
.page-header p {
  margin: 4px 0 0;
  color: var(--rl-color-text-muted);
  font-size: 0.9em;
}

.history-layout {
  display: grid;
  /* Timeline stays a readable fixed-ish width; the diff takes all remaining
     space so wide screens are used rather than letterboxed. */
  grid-template-columns: minmax(340px, 460px) 1fr;
  gap: 20px;
  align-items: start;
}
@media (max-width: 820px) {
  .history-layout {
    grid-template-columns: 1fr;
  }
}

.card {
  background: var(--rl-color-bg-raised);
  border: 1px solid var(--rl-color-border);
  border-radius: 8px;
  padding: 16px;
}

/* Timeline */
.timeline {
  list-style: none;
  margin: 0;
  padding: 0;
}
.timeline-item {
  display: flex;
  align-items: center;
  gap: 8px;
  border-radius: 6px;
  padding: 2px;
}
.timeline-item.selected {
  background: var(--rl-color-bg-hover);
}
.timeline-select {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: 8px;
  flex: 1;
  background: none;
  border: none;
  text-align: left;
  cursor: pointer;
  color: var(--rl-color-text);
  padding: 8px;
  border-radius: 6px;
}
.timeline-select:hover {
  background: var(--rl-color-bg-hover);
}
.timeline-badge {
  text-transform: uppercase;
  font-size: 0.65em;
  font-weight: 700;
  letter-spacing: 0.03em;
  color: var(--rl-color-text-muted);
  min-width: 4em;
}
.timeline-badge[data-op='delete'] {
  color: var(--rl-color-danger);
}
.timeline-badge[data-op='rename'] {
  color: var(--rl-color-status-amber);
}
.timeline-badge[data-op='create'] {
  color: var(--rl-color-status-green);
}
.timeline-ver {
  font-variant-numeric: tabular-nums;
  font-weight: 600;
}
.timeline-who {
  flex: 1;
  min-width: 6em;
}
.timeline-when,
.timeline-note {
  color: var(--rl-color-text-muted);
  font-size: 0.82em;
}

/* Diff */
.compare-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.compare-label {
  font-weight: 600;
}
.compare-select {
  background: var(--rl-color-bg-raised, var(--rl-color-bg-raised));
  color: var(--rl-color-text);
  border: 1px solid var(--rl-color-border);
  border-radius: 6px;
  padding: 6px 8px;
  font: inherit;
  cursor: pointer;
}
.compare-swap {
  padding: 4px 8px;
  font-size: 1em;
  line-height: 1;
}
.compare-caption {
  color: var(--rl-color-text-muted);
  font-size: 0.85em;
  margin: 6px 0 14px;
}
.diff-arrow {
  color: var(--rl-color-text-muted);
  font-weight: 400;
}
.prop-diff {
  margin-bottom: 16px;
}
.prop-row {
  display: grid;
  grid-template-columns: 8em 1fr;
  gap: 12px;
  align-items: center;
  padding: 6px 0;
  border-bottom: 1px solid var(--rl-color-border);
}
.prop-label {
  font-weight: 600;
  color: var(--rl-color-text-muted);
  font-size: 0.85em;
}
.prop-values {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.prop-val {
  color: var(--rl-color-text);
}
.prop-val--old {
  color: var(--rl-color-text-muted);
  text-decoration: line-through;
}
.prop-arrow {
  color: var(--rl-color-text-muted);
}
.prop-tag {
  font-size: 0.7em;
  font-weight: 700;
  text-transform: uppercase;
  padding: 1px 6px;
  border-radius: 4px;
}
.prop-tag--add {
  color: var(--rl-color-status-green);
  border: 1px solid var(--rl-color-status-green);
}
.prop-tag--del {
  color: var(--rl-color-danger);
  border: 1px solid var(--rl-color-danger);
}

.content-diff-label {
  font-weight: 600;
  margin-bottom: 6px;
}
.content-diff {
  background: var(--rl-color-bg);
  border: 1px solid var(--rl-color-border);
  padding: 12px;
  border-radius: 6px;
  max-height: 420px;
  overflow-y: auto;
}
.rel-arrow {
  color: var(--rl-color-text-muted);
  font-family: var(--mono-font, monospace);
}
</style>
