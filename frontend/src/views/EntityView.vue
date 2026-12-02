<script setup lang="ts">
/**
 * The detail screen of one entity. When an entity page of the type sets
 * `replaces_detail` and serves this reader its detail tab, the screen opens
 * that tab instead, so every link to the entity lands on the page
 * (TKT-PUIG4HD). The query goes along, so `?world=` and list context stay.
 * `?plain=1` keeps the plain screen.
 */
import { computed, watchEffect } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import EntityDetail from '@/components/entity/EntityDetail.vue'
import { usePageStore } from '@/stores/pages'
import { useSpaceStore } from '@/stores/space'
import { pageTabPath } from '@/utils/pageContext'

const props = defineProps<{
  type: string
  id: string
}>()

const route = useRoute()
const router = useRouter()
const pageStore = usePageStore()
const spaceStore = useSpaceStore()

const detailPath = computed(() => {
  if (route.query.plain === '1') return undefined
  for (const [page, cfg] of Object.entries(pageStore.pages)) {
    if (!cfg.replaces_detail || cfg.entity_type !== props.type) continue
    const tab = cfg.tabs.find((t) => t.view === 'detail')
    if (tab) return spaceStore.href(pageTabPath({ page, tab: tab.id, entity: props.id }))
  }
  return undefined
})

watchEffect(() => {
  if (detailPath.value) void router.replace({ path: detailPath.value, query: route.query })
})
</script>

<template>
  <EntityDetail v-if="!detailPath" :entity-type="type" :entity-id="id" names-tab />
</template>
