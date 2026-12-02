import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, reactive } from 'vue'
import EntityView from './EntityView.vue'
import { usePageStore } from '@/stores/pages'
import type { SidebarPage } from '@/types'

// An entity page with replaces_detail takes over the type's detail screen
// (TKT-PUIG4HD).

const replaceMock = vi.fn()
const routeState = reactive<{ path: string; query: Record<string, string> }>({ path: '/', query: {} })
vi.mock('vue-router', () => ({
  useRouter: () => ({ replace: replaceMock }),
  useRoute: () => routeState,
}))
vi.mock('@/components/entity/EntityDetail.vue', () => ({
  __esModule: true,
  default: defineComponent({ name: 'EntityDetail', setup: () => () => h('div', { class: 'stub-detail' }) }),
}))

function clusterPage(over: Partial<SidebarPage> = {}): SidebarPage {
  return {
    label: 'Cluster',
    entity_type: 'cluster',
    replaces_detail: true,
    tabs: [
      { id: 'board', label: 'Board', view: 'kanban', target: 'b', scope: 'relation' },
      { id: 'detail', label: 'Detail', view: 'detail', scope: 'root' },
    ],
    ...over,
  }
}

beforeEach(() => {
  setActivePinia(createPinia())
  replaceMock.mockReset()
  routeState.query = {}
})

const mounted: VueWrapper[] = []
afterEach(() => {
  for (const w of mounted.splice(0)) w.unmount()
})

async function mountView(id = 'CL-1') {
  const wrapper = mount(EntityView, { props: { type: 'cluster', id } })
  mounted.push(wrapper)
  await flushPromises()
  return wrapper
}

describe('EntityView', () => {
  it('opens the detail tab of the type detail page, keeping the query', async () => {
    usePageStore().set({ cl: clusterPage() })
    routeState.query = { world: 'w1' }
    const wrapper = await mountView('CL-1@face')
    expect(replaceMock).toHaveBeenCalledWith({ path: '/p/cl/CL-1%40face/detail', query: { world: 'w1' } })
    expect(wrapper.find('.stub-detail').exists()).toBe(false)
  })

  it('shows the plain screen without replaces_detail', async () => {
    usePageStore().set({ cl: clusterPage({ replaces_detail: false }) })
    const wrapper = await mountView()
    expect(replaceMock).not.toHaveBeenCalled()
    expect(wrapper.find('.stub-detail').exists()).toBe(true)
  })

  it('shows the plain screen when the reader cannot see the detail tab', async () => {
    usePageStore().set({ cl: clusterPage({ tabs: [] }) })
    await mountView()
    expect(replaceMock).not.toHaveBeenCalled()
  })

  it('waits for the sidebar, then falls back to the plain screen', async () => {
    vi.useFakeTimers()
    try {
      const wrapper = await mountView()
      expect(wrapper.find('.stub-detail').exists()).toBe(false)
      await vi.advanceTimersByTimeAsync(1500)
      expect(wrapper.find('.stub-detail').exists()).toBe(true)
    } finally {
      vi.useRealTimers()
    }
  })

  it('shows the plain screen with ?plain=1', async () => {
    usePageStore().set({ cl: clusterPage() })
    routeState.query = { plain: '1' }
    const wrapper = await mountView()
    expect(replaceMock).not.toHaveBeenCalled()
    expect(wrapper.find('.stub-detail').exists()).toBe(true)
  })
})
