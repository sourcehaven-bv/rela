<script setup lang="ts">
/**
 * Page controls for a list.
 *
 * A thin adapter over RlPagination: rela speaks `meta` + `page-change`, the
 * library speaks `page`/`pageCount` + `update:page`. Keeping the adapter means
 * the call sites and their tests are unchanged by the swap.
 *
 * The H/L shortcut hints the hand-rolled version printed on prev/next are gone
 * — RlPagination has no slot for them. The shortcuts themselves still work;
 * only the printed hint is missing (reported to the library).
 */
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import RlPagination from 'rela-components/components/data/RlPagination.vue'
import type { ListMeta } from '@/types'

const { t } = useI18n()

const props = defineProps<{
  meta: ListMeta
  /** The deepest row the server serves; pages past it are not offered. */
  maxRows?: number
}>()

const emit = defineEmits<{
  'page-change': [page: number]
}>()

const pageCount = computed(
  () => Math.ceil(Math.min(props.meta.total, props.maxRows ?? Infinity) / props.meta.per_page)
)

const summary = computed(() => {
  const first = (props.meta.page - 1) * props.meta.per_page + 1
  const last = Math.min(props.meta.page * props.meta.per_page, props.meta.total)
  return t('list.pagination.summary', { first, last, total: props.meta.total })
})

function onPage(page: number) {
  if (page < 1 || page > pageCount.value || page === props.meta.page) return
  emit('page-change', page)
}
</script>

<template>
  <RlPagination
    :page="meta.page"
    :page-count="pageCount"
    :summary="summary"
    @update:page="onPage"
  />
</template>
