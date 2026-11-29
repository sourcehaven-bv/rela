<script setup lang="ts">
// Renders a `rows` property (TKT-0VGEGH3) as a read-only table. The server
// marks rows read-only on the data-entry surface in v1, so this widget never
// emits `update:modelValue` and the form never sends the value.
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { WidgetProps } from './types'

const props = defineProps<WidgetProps>()
const { t } = useI18n()

const fields = computed(() => Object.keys(props.propertyDef?.rows?.fields ?? {}).sort())
const rows = computed<Record<string, unknown>[]>(() =>
  Array.isArray(props.modelValue)
    ? props.modelValue.filter(
        (r): r is Record<string, unknown> => typeof r === 'object' && r !== null && !Array.isArray(r),
      )
    : [],
)
const label = (name: string) => props.propertyDef?.rows?.fields[name]?.label ?? name
const cell = (v: unknown) => (v === undefined || v === null ? '' : String(v))
</script>

<template>
  <div :id="id" class="rows-widget" :aria-describedby="describedBy">
    <table v-if="rows.length > 0">
      <thead>
        <tr>
          <th v-for="f in fields" :key="f" scope="col">{{ label(f) }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(row, i) in rows" :key="i">
          <td v-for="f in fields" :key="f">{{ cell(row[f]) }}</td>
        </tr>
      </tbody>
    </table>
    <span v-else class="display-value">-</span>
    <span v-if="mode === 'edit'" class="rows-note">{{ t('widgets.rows.readOnly') }}</span>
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
}
.rows-note {
  color: var(--rl-text-muted, inherit);
  font-size: 0.875em;
}
</style>
