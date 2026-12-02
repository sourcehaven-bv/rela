<script setup lang="ts">
/**
 * Spreadsheet-style editor over a mutable record type.
 *
 * A column per day of a week, a row per owner or per value of `row_field`.
 * A cell sums the value field of its rows. Saving a cell appends a row, changes
 * its one row with the revision it read, or deletes it when cleared. A cell
 * with several rows is read-only. The server checks every write. A save that
 * meets a newer revision (409), or an append into a cell that the server says
 * is no longer empty, re-reads the cell and shows the other value: Enter
 * saves the typed value over it, Escape takes it, and leaving the cell any
 * other way saves nothing. Owners are shown 100 at a
 * time, the batch read's cap. A truncated week is read-only.
 */
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import RlButton from 'rela-components/components/common/RlButton.vue'
import {
  appendRecord,
  deleteRecord,
  getErrorMessage,
  getRecordTypes,
  listAllEntities,
  listRecordBatch,
  updateRecord,
  type RecordRow,
  type RecordTypeInfo,
} from '@/api'
import { ApiError } from '@/api/errors'
import { usePageTitle } from '@/composables/useDocumentTitle'
import { intlLocale } from '@/i18n/locale'
import { useSchemaStore } from '@/stores/schema'
import type { Entity } from '@/types/entity'
import { entityDisplayTitle } from '@/utils/entityDisplay'
import {
  addDays,
  cellKey,
  foldCells,
  formatSum,
  localToday,
  parsePaste,
  planEdit,
  serialByKey,
  spliceDay,
  weekDays,
  weekStart,
  type GridCell,
} from '@/utils/recordGrid'

const props = defineProps<{ id: string }>()
const OWNER_PAGE = 100
const { t } = useI18n()
const schemaStore = useSchemaStore()

const config = computed(() => schemaStore.getGrid(props.id))
usePageTitle(() => config.value?.title || props.id)

const recordType = ref<RecordTypeInfo | null>(null)
const owners = ref<Entity[]>([])
const owner = ref('')
const ownerPage = ref(0)
const monday = ref(weekStart(localToday()))
const rows = ref<RecordRow[]>([])
const truncated = ref(false)
const error = ref('')
const loading = ref(false)
const extraRowKeys = ref<string[]>([])
const newRowKey = ref('')

const drafts = ref<Record<string, string>>({})
const cellState = ref<
  Record<
    string,
    {
      status: 'saving' | 'error' | 'conflict'
      message?: string
      theirs?: string
      conflicted?: boolean
    }
  >
>({})

const days = computed(() => weekDays(monday.value))
const pageOwners = computed(() =>
  owners.value.slice(ownerPage.value * OWNER_PAGE, (ownerPage.value + 1) * OWNER_PAGE)
)
const ownerPages = computed(() => Math.ceil(owners.value.length / OWNER_PAGE))
const byRowField = computed(() => !!config.value?.row_field)
const rowField = computed(() => recordType.value?.fields?.[config.value?.row_field ?? ''])
const valueScale = computed(() => recordType.value?.fields?.[config.value?.value ?? '']?.scale ?? 2)

async function loadSetup() {
  const cfg = config.value
  if (!cfg) return
  error.value = ''
  ownerPage.value = 0
  try {
    const types = await getRecordTypes()
    recordType.value = types.find((x) => x.key === cfg.records) ?? null
    const list = schemaStore.getList(cfg.owners)
    if (!list) throw new Error(t('grid.unknownList', { list: cfg.owners }))
    const res = await listAllEntities(list.entity, { list_id: cfg.owners })
    owners.value = res.data
    if (!owners.value.some((o) => o.id === owner.value)) owner.value = owners.value[0]?.id ?? ''
  } catch (e) {
    error.value = getErrorMessage(e)
  }
}

let loadSeq = 0
async function loadRows() {
  const cfg = config.value
  const ids = byRowField.value
    ? owner.value
      ? [owner.value]
      : []
    : pageOwners.value.map((o) => o.id)
  if (!cfg || ids.length === 0) {
    rows.value = []
    return
  }
  const seq = ++loadSeq
  loading.value = true
  try {
    const res = await listRecordBatch(
      cfg.records,
      ids,
      `${monday.value}T00:00:00Z`,
      `${addDays(monday.value, 7)}T00:00:00Z`
    )
    if (seq !== loadSeq) return
    error.value = ''
    rows.value = res.records
    truncated.value = !!res.truncated
    drafts.value = {}
    cellState.value = {}
  } catch (e) {
    if (seq === loadSeq) error.value = getErrorMessage(e)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

watch(
  () => props.id,
  () => void loadSetup().then(loadRows),
  { immediate: true }
)
watch([monday, owner, ownerPage], () => {
  extraRowKeys.value = []
  void loadRows()
})

function rowKeyOf(r: RecordRow): string | undefined {
  if (!byRowField.value) return r.owner
  if (r.owner !== owner.value) return undefined
  const v = r.fields[config.value?.row_field ?? '']
  return v === undefined || v === null ? '' : String(v)
}

const cells = computed(() => foldCells(rows.value, config.value?.value ?? '', rowKeyOf))

interface GridRowDef {
  key: string
  label: string
}

const gridRows = computed<GridRowDef[]>(() => {
  if (!byRowField.value)
    return pageOwners.value.map((o) => ({ key: o.id, label: entityDisplayTitle(o) }))
  const keys = new Set<string>(rowField.value?.values ?? [])
  for (const r of rows.value) {
    const k = rowKeyOf(r)
    if (k !== undefined) keys.add(k)
  }
  for (const k of extraRowKeys.value) keys.add(k)
  return [...keys].map((k) => ({ key: k, label: k === '' ? t('grid.noValue') : k }))
})

const canAddRow = computed(() => byRowField.value && !rowField.value?.values?.length)

function addRow() {
  const k = newRowKey.value.trim()
  if (k && !gridRows.value.some((r) => r.key === k)) extraRowKeys.value.push(k)
  newRowKey.value = ''
}

function cellAt(rowKey: string, date: string): GridCell | undefined {
  return cells.value.get(cellKey(rowKey, date))
}

function shown(rowKey: string, date: string): string {
  const k = cellKey(rowKey, date)
  if (k in drafts.value) return drafts.value[k]
  return formatSum(cellAt(rowKey, date)?.sum ?? 0, valueScale.value)
}

function rowTotal(rowKey: string): string {
  return formatSum(
    days.value.reduce((s, dt) => s + (cellAt(rowKey, dt)?.sum ?? 0), 0),
    valueScale.value
  )
}
function dayTotal(date: string): string {
  return formatSum(
    gridRows.value.reduce((s, r) => s + (cellAt(r.key, date)?.sum ?? 0), 0),
    valueScale.value
  )
}
const grandTotal = computed(() =>
  formatSum(
    gridRows.value.reduce(
      (s, r) => days.value.reduce((t2, dt) => t2 + (cellAt(r.key, dt)?.sum ?? 0), s),
      0
    ),
    valueScale.value
  )
)

function replaceRow(next: RecordRow) {
  rows.value = rows.value.map((r) => (r.id === next.id ? next : r))
}

const runSerial = serialByKey()

function commit(rowKey: string, date: string, overwrite = false): Promise<void> {
  const own = cellOwner(rowKey)
  return runSerial(cellKey(rowKey, date), () => saveCell(rowKey, date, own, overwrite))
}

function cellOwner(rowKey: string): string {
  return byRowField.value ? owner.value : rowKey
}

async function rereadCell(rowKey: string, date: string, own: string): Promise<string> {
  const cfg = config.value
  if (!cfg) return ''
  const res = await listRecordBatch(
    cfg.records,
    [own],
    `${date}T00:00:00Z`,
    `${addDays(date, 1)}T00:00:00Z`
  )
  rows.value = spliceDay(rows.value, own, date, res.records)
  return formatSum(cellAt(rowKey, date)?.sum ?? 0, valueScale.value)
}

function markConflict(k: string, theirs: string) {
  cellState.value[k] = {
    status: 'conflict',
    theirs,
    message: t('grid.conflict', { value: theirs }),
  }
}

/**
 * A cell in conflict saves only on an explicit Enter (`overwrite`), until a
 * save succeeds: a failed Enter keeps the cell marked `conflicted`.
 */
async function saveCell(rowKey: string, date: string, own: string, overwrite: boolean) {
  const cfg = config.value
  const k = cellKey(rowKey, date)
  if (!cfg || truncated.value || !(k in drafts.value)) return
  const prev = cellState.value[k]
  const conflicted = prev?.status === 'conflict' || !!prev?.conflicted
  if (conflicted && !overwrite) return
  const typed = drafts.value[k]
  const plan = planEdit(cellAt(rowKey, date), typed)
  if (plan.op === 'none') {
    delete drafts.value[k]
    return
  }
  if (plan.op === 'blocked') {
    cellState.value[k] = {
      status: 'error',
      message: t(plan.reason === 'several' ? 'grid.blocked.several' : 'grid.blocked.invalid'),
      conflicted,
    }
    return
  }
  cellState.value[k] = { status: 'saving', conflicted }
  try {
    if (plan.op === 'append') {
      const theirs = await rereadCell(rowKey, date, own)
      if (cellAt(rowKey, date)?.rows.length) return markConflict(k, theirs)
      const fields: Record<string, unknown> = { [cfg.value]: plan.value }
      if (cfg.row_field && rowKey !== '') fields[cfg.row_field] = rowKey
      const created = await appendRecord(cfg.records, {
        owner: own,
        ts: `${date}T00:00:00Z`,
        fields,
      })
      rows.value = [...rows.value, created]
    } else if (plan.op === 'update') {
      replaceRow(
        await updateRecord(cfg.records, plan.row.id, plan.row.revision ?? 0, {
          [cfg.value]: plan.value,
        })
      )
    } else {
      await deleteRecord(cfg.records, plan.row.id, plan.row.revision ?? 0)
      rows.value = rows.value.filter((r) => r.id !== plan.row.id)
    }
    if (drafts.value[k] === typed) delete drafts.value[k]
    delete cellState.value[k]
  } catch (e) {
    if (!(e instanceof ApiError && e.status === 409)) {
      cellState.value[k] = { status: 'error', message: getErrorMessage(e), conflicted }
      return
    }
    try {
      markConflict(k, (await rereadCell(rowKey, date, own)) || '0')
    } catch (e2) {
      cellState.value[k] = { status: 'error', message: getErrorMessage(e2), conflicted }
    }
  }
}

function onInput(rowKey: string, date: string, ev: Event) {
  drafts.value[cellKey(rowKey, date)] = (ev.target as HTMLInputElement).value
}

const tableEl = ref<HTMLTableElement | null>(null)

function focusCell(r: number, c: number) {
  const input = tableEl.value?.querySelector<HTMLInputElement>(
    `input[data-r="${r}"][data-c="${c}"]`
  )
  input?.focus()
  input?.select()
}

function onKeydown(r: number, c: number, ev: KeyboardEvent) {
  const el = ev.target as HTMLInputElement
  const atStart = el.selectionStart === 0
  const atEnd = el.selectionEnd === el.value.length
  const move: Record<string, [number, number] | undefined> = {
    ArrowUp: [r - 1, c],
    ArrowDown: [r + 1, c],
    Enter: [r + 1, c],
    ArrowLeft: atStart ? [r, c - 1] : undefined,
    ArrowRight: atEnd ? [r, c + 1] : undefined,
  }
  if (ev.key === 'Escape') {
    delete drafts.value[cellKey(gridRows.value[r].key, days.value[c])]
    delete cellState.value[cellKey(gridRows.value[r].key, days.value[c])]
    return
  }
  const to = move[ev.key]
  if (!to) return
  ev.preventDefault()
  void commit(gridRows.value[r].key, days.value[c], ev.key === 'Enter')
  focusCell(to[0], to[1])
}

async function onPaste(r: number, c: number, ev: ClipboardEvent) {
  const text = ev.clipboardData?.getData('text/plain') ?? ''
  if (!text.includes('\t') && !text.includes('\n')) return
  ev.preventDefault()
  const block = parsePaste(text)
  const writes: Promise<void>[] = []
  block.forEach((line, i) =>
    line.forEach((value, j) => {
      const row = gridRows.value[r + i]
      const date = days.value[c + j]
      if (!row || !date) return
      drafts.value[cellKey(row.key, date)] = value
      writes.push(commit(row.key, date))
    })
  )
  await Promise.all(writes)
  await nextTick()
}

function cellTitle(rowKey: string, date: string): string | undefined {
  const st = cellState.value[cellKey(rowKey, date)]
  if (st?.message) return st.message
  const n = cellAt(rowKey, date)?.rows.length ?? 0
  return n > 1 ? t('grid.blocked.several') : undefined
}

function dayLabel(date: string): string {
  return new Intl.DateTimeFormat(intlLocale(), {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    timeZone: 'UTC',
  }).format(new Date(`${date}T00:00:00Z`))
}
</script>

<template>
  <div class="grid-view">
    <div class="grid-head">
      <h1>{{ config?.title || id }}</h1>
      <div class="grid-week">
        <RlButton size="sm" @click="monday = addDays(monday, -7)">{{
          t('grid.previousWeek')
        }}</RlButton>
        <RlButton size="sm" @click="monday = weekStart(localToday())">{{
          t('grid.thisWeek')
        }}</RlButton>
        <RlButton size="sm" @click="monday = addDays(monday, 7)">{{ t('grid.nextWeek') }}</RlButton>
        <span class="grid-range">{{
          t('grid.range', { from: dayLabel(days[0]), to: dayLabel(days[6]) })
        }}</span>
      </div>
      <label v-if="byRowField" class="grid-owner">
        <span>{{ t('grid.owner') }}</span>
        <select v-model="owner">
          <option v-for="o in owners" :key="o.id" :value="o.id">{{ entityDisplayTitle(o) }}</option>
        </select>
      </label>
      <span v-if="truncated" class="grid-flag">{{ t('grid.truncated') }}</span>
      <div v-if="!byRowField && ownerPages > 1" class="grid-week">
        <RlButton size="sm" :disabled="ownerPage === 0" @click="ownerPage--">{{
          t('grid.previousOwners')
        }}</RlButton>
        <span class="grid-range">{{
          t('grid.ownerRange', {
            from: ownerPage * OWNER_PAGE + 1,
            to: ownerPage * OWNER_PAGE + pageOwners.length,
            total: owners.length,
          })
        }}</span>
        <RlButton size="sm" :disabled="ownerPage >= ownerPages - 1" @click="ownerPage++">{{
          t('grid.nextOwners')
        }}</RlButton>
      </div>
    </div>

    <div v-if="!config" class="grid-error">{{ t('grid.unknown') }}</div>
    <div v-else-if="recordType && !recordType.mutable" class="grid-error">
      {{ t('grid.notMutable') }}
    </div>
    <div v-else-if="error" class="grid-error">{{ error }}</div>

    <table v-else ref="tableEl" class="grid-table" :aria-busy="loading">
      <thead>
        <tr>
          <th scope="col">{{ byRowField ? config.row_field : t('grid.owner') }}</th>
          <th v-for="dt in days" :key="dt" scope="col" class="num">{{ dayLabel(dt) }}</th>
          <th scope="col" class="num">{{ t('grid.total') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(row, r) in gridRows" :key="row.key">
          <th scope="row">{{ row.label }}</th>
          <td
            v-for="(dt, c) in days"
            :key="dt"
            class="num"
            :class="cellState[cellKey(row.key, dt)]?.status"
          >
            <input
              :data-r="r"
              :data-c="c"
              :value="shown(row.key, dt)"
              :readonly="truncated || (cellAt(row.key, dt)?.rows.length ?? 0) > 1"
              :title="cellTitle(row.key, dt)"
              :aria-label="`${row.label} ${dayLabel(dt)}`"
              inputmode="decimal"
              @input="onInput(row.key, dt, $event)"
              @blur="commit(row.key, dt)"
              @keydown="onKeydown(r, c, $event)"
              @paste="onPaste(r, c, $event)"
              @focus="($event.target as HTMLInputElement).select()"
            />
            <span
              v-if="cellState[cellKey(row.key, dt)]?.status === 'conflict'"
              class="grid-theirs"
              data-testid="grid-theirs"
              >{{ t('grid.theirs', { value: cellState[cellKey(row.key, dt)]?.theirs }) }}</span
            >
          </td>
          <td class="num total">{{ rowTotal(row.key) }}</td>
        </tr>
        <tr v-if="gridRows.length === 0">
          <td :colspan="days.length + 2" class="grid-empty">{{ t('grid.empty') }}</td>
        </tr>
      </tbody>
      <tfoot>
        <tr>
          <th scope="row">{{ t('grid.total') }}</th>
          <td v-for="dt in days" :key="dt" class="num total">{{ dayTotal(dt) }}</td>
          <td class="num total">{{ grandTotal }}</td>
        </tr>
      </tfoot>
    </table>

    <form v-if="canAddRow && config && !error" class="grid-add" @submit.prevent="addRow">
      <input
        v-model="newRowKey"
        :placeholder="t('grid.addRowPlaceholder', { field: config.row_field })"
      />
      <RlButton type="submit" size="sm">{{ t('grid.addRow') }}</RlButton>
    </form>
  </div>
</template>

<style scoped src="./GridView.css"></style>
