<script setup lang="ts">
// Renders a `rows` property (TKT-0VGEGH3) as a table. In edit mode each cell
// is the registry widget for its field, and rows can be added up to `max`,
// removed and moved. Every change emits the whole list (TKT-4J1Y2N4); a row
// it adds gets a stable key (TKT-JM663OU), so autosave can send row ops.
//
// Server findings arrive as `rowIssues` and show at their row. Once the user
// changes the list they no longer match its rows, so edit mode hides them
// until the next save reports again.
//
// A stored value that breaks the declaration (a hand-edited file) shows
// read-only with the reason, and the widget never emits, so a save keeps it.
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PropertyDef } from '@/types'
import type { RowIssue, WidgetProps } from './types'
import RlButton from 'rela-components/components/common/RlButton.vue'
import { defaultRegistry } from './registry'
import { rowsShapeProblem } from './rowIssues'
import { newRowKey, ROW_KEY } from '@/composables/rowOps'

type Row = Record<string, unknown>

const props = defineProps<WidgetProps>()
const emit = defineEmits<{ 'update:modelValue': [value: unknown] }>()
const { t } = useI18n()

const fieldDefs = computed<Record<string, PropertyDef>>(() => props.propertyDef?.rows?.fields ?? {})
const fields = computed(() => Object.keys(fieldDefs.value).sort())
const max = computed(() => props.propertyDef?.rows?.max ?? Infinity)
const malformed = computed(() => rowsShapeProblem(props.modelValue, fieldDefs.value, max.value))
const rows = computed<Row[]>(() =>
  !malformed.value && Array.isArray(props.modelValue) ? (props.modelValue as Row[]) : []
)
const malformedKeys = {
  notList: 'widgets.rows.malformed.notList',
  notObject: 'widgets.rows.malformed.notObject',
  tooMany: 'widgets.rows.malformed.tooMany',
  unknownField: 'widgets.rows.malformed.unknownField',
  nestedCell: 'widgets.rows.malformed.nestedCell',
} as const
const rawValue = computed(() => JSON.stringify(props.modelValue, null, 2))
const editing = computed(() => props.mode === 'edit' && !props.disabled && !malformed.value)
const atMax = computed(() => rows.value.length >= max.value)
const changed = ref(false)
watch(
  () => props.rowIssues,
  () => (changed.value = false)
)

let nextRowKey = 0
const rowKeys = ref<number[]>([])
watch(
  () => rows.value.length,
  (n) => {
    while (rowKeys.value.length < n) rowKeys.value.push(nextRowKey++)
    rowKeys.value.length = n
  },
  { immediate: true }
)

const label = (name: string) => fieldDefs.value[name]?.label || name
const cellWidget = (name: string) => defaultRegistry.resolve(undefined, fieldDefs.value[name])
const cellId = (i: number, name: string) => `${props.id ?? 'rows'}-${i}-${name}`

const visibleIssues = computed<RowIssue[]>(() =>
  editing.value && changed.value ? [] : (props.rowIssues ?? [])
)
const issuesAt = (i: number) => visibleIssues.value.filter((x) => x.row === i)
const cellInvalid = (i: number, name: string) =>
  issuesAt(i).some((x) => x.field === name && x.severity === 'error')
const unplaced = computed(() =>
  visibleIssues.value.filter((x) => x.row < 0 || x.row >= rows.value.length)
)

function isEmptyCell(v: unknown) {
  return v === undefined || v === null || v === ''
}

function commit(next: Row[], keys: number[] = rowKeys.value) {
  rowKeys.value = keys
  changed.value = true
  emit('update:modelValue', next)
}

function setCell(i: number, name: string, value: unknown) {
  const row: Row = { ...rows.value[i] }
  if (isEmptyCell(value)) delete row[name]
  else row[name] = value
  commit(rows.value.map((r, j) => (j === i ? row : r)))
}

function addRow() {
  if (!atMax.value)
    commit([...rows.value, { [ROW_KEY]: newRowKey() }], [...rowKeys.value, nextRowKey++])
}

function removeRow(i: number) {
  commit(
    rows.value.filter((_, j) => j !== i),
    rowKeys.value.filter((_, j) => j !== i)
  )
}

function moveRow(i: number, to: number) {
  if (to < 0 || to >= rows.value.length) return
  const next = [...rows.value]
  const keys = [...rowKeys.value]
  ;[next[i], next[to]] = [next[to], next[i]]
  ;[keys[i], keys[to]] = [keys[to], keys[i]]
  commit(next, keys)
}
</script>

<template>
  <div :id="editing ? undefined : id" class="rows-widget" :aria-describedby="describedBy">
    <template v-if="malformed">
      <p class="rows-issue rows-issue--error" role="alert">
        {{
          t(malformedKeys[malformed.kind], {
            n: malformed.row,
            field: malformed.field,
            max,
          })
        }}
        {{ t('widgets.rows.malformedKept') }}
      </p>
      <pre class="rows-raw">{{ rawValue }}</pre>
    </template>
    <table v-else-if="rows.length > 0">
      <thead>
        <tr>
          <th v-for="f in fields" :key="f" scope="col">{{ label(f) }}</th>
          <th v-if="editing" scope="col" class="rows-actions-head">
            <span class="rows-sr-only">{{ t('widgets.rows.actions') }}</span>
          </th>
        </tr>
      </thead>
      <tbody>
        <template v-for="(row, i) in rows" :key="rowKeys[i] ?? i">
          <tr :class="{ 'rows-row--issue': issuesAt(i).length > 0 }">
            <td v-for="f in fields" :key="f">
              <label v-if="editing" class="rows-sr-only" :for="cellId(i, f)">
                {{ t('widgets.rows.cellLabel', { field: label(f), n: i + 1 }) }}
              </label>
              <component
                :is="cellWidget(f)"
                :id="editing ? cellId(i, f) : undefined"
                :mode="editing ? 'edit' : 'display'"
                :model-value="row[f]"
                :property-def="fieldDefs[f]"
                :property-name="f"
                :label="t('widgets.rows.cellLabel', { field: label(f), n: i + 1 })"
                :required="fieldDefs[f]?.required"
                :invalid="cellInvalid(i, f)"
                :entity-type="entityType"
                @update:model-value="(v: unknown) => setCell(i, f, v)"
              />
            </td>
            <td v-if="editing" class="rows-actions">
              <RlButton
                size="sm"
                icon="arrow-up"
                :aria-label="t('widgets.rows.moveUp', { n: i + 1 })"
                :disabled="i === 0"
                @click="moveRow(i, i - 1)"
              />
              <RlButton
                size="sm"
                icon="arrow-down"
                :aria-label="t('widgets.rows.moveDown', { n: i + 1 })"
                :disabled="i === rows.length - 1"
                @click="moveRow(i, i + 1)"
              />
              <RlButton
                size="sm"
                icon="close"
                :aria-label="t('widgets.rows.remove', { n: i + 1 })"
                @click="removeRow(i)"
              />
            </td>
          </tr>
          <tr v-for="(issue, k) in issuesAt(i)" :key="`issue-${i}-${k}`" class="rows-issue-row">
            <td
              :colspan="fields.length + (editing ? 1 : 0)"
              :class="`rows-issue rows-issue--${issue.severity}`"
              :role="issue.severity === 'error' ? 'alert' : undefined"
            >
              {{ issue.message }}
            </td>
          </tr>
        </template>
      </tbody>
    </table>
    <span v-else-if="!editing" class="display-value">-</span>
    <p
      v-for="(issue, k) in unplaced"
      :key="`unplaced-${k}`"
      :class="`rows-issue rows-issue--${issue.severity}`"
    >
      {{ issue.message }}
    </p>
    <div v-if="editing" class="rows-footer">
      <RlButton :id="id" size="sm" icon="plus" :disabled="atMax" @click="addRow">
        {{ t('widgets.rows.add') }}
      </RlButton>
      <span v-if="Number.isFinite(max)" class="rows-bound">
        {{ t('widgets.rows.bound', { n: rows.length, max }) }}
      </span>
    </div>
  </div>
</template>

<style scoped>
.rows-widget table {
  border-collapse: collapse;
}
.rows-widget th,
.rows-widget td {
  padding: var(--rl-space-1, 0.25rem) var(--rl-space-2, 0.5rem);
  text-align: left;
  vertical-align: top;
}
.rows-widget tbody td {
  height: 1.75em;
}
.rows-actions {
  white-space: nowrap;
}
.rows-row--issue td {
  background: var(--rl-color-danger-subtle, transparent);
}
.rows-issue {
  margin: 0;
  font-size: var(--font-size-sm, 0.875em);
}
.rows-issue--error {
  color: var(--rl-color-danger);
}
.rows-issue--warning {
  color: var(--rl-color-warning, inherit);
}
.rows-footer {
  display: flex;
  align-items: center;
  gap: var(--space-sm, 0.5rem);
  margin-top: var(--space-2xs, 0.25rem);
}
.rows-bound {
  color: var(--rl-color-text-subtle, inherit);
  font-size: var(--font-size-sm, 0.875em);
}
.rows-raw {
  margin: var(--space-2xs, 0.25rem) 0 0;
  white-space: pre-wrap;
  font-size: var(--font-size-sm, 0.875em);
}
.rows-sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0 0 0 0);
  white-space: nowrap;
}
</style>
