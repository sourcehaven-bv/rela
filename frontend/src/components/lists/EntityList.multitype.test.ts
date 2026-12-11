import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import type { VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { PiniaColada } from '@pinia/colada'
import EntityList from './EntityList.vue'
import { useSchemaStore } from '@/stores/schema'
import { withPageHeader } from '@/composables/pageHeaderTestHost'
import type { Entity, ListResponse } from '@/types'

// A list with several types (`entities` on its config) reads its rows from
// /_lists/{id}/rows, never from a type-keyed endpoint, labels each row with
// its type and offers a create button per type the server allows.

const listRowsMock = vi.fn()
const listEntitiesMock = vi.fn()
vi.mock('@/api', async (orig) => ({
  ...(await orig<typeof import('@/api')>()),
  listRows: (...args: unknown[]) => listRowsMock(...args),
  listEntities: (...args: unknown[]) => listEntitiesMock(...args),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
  useRoute: () => ({ query: {}, path: '/list/inbox', name: 'list' }),
  RouterLink: { props: ['to'], template: '<a><slot /></a>' },
}))

describe('EntityList with several types', () => {
  const listId = 'inbox'
  const rows: Entity[] = [
    { id: 'BUG-1', type: 'bug', properties: { title: 'Crash on save' } },
    { id: 'TKT-1', type: 'ticket', properties: { title: 'Add export' } },
  ]

  let pinia: ReturnType<typeof createPinia>
  const mounted: VueWrapper[] = []

  beforeEach(() => {
    pinia = createPinia()
    setActivePinia(pinia)
    listRowsMock.mockReset()
    listEntitiesMock.mockReset()
    const schemaStore = useSchemaStore()
    schemaStore.lists.set(listId, {
      id: listId,
      title: 'Inbox',
      entity: '',
      entities: ['ticket', 'bug'],
      create_forms: { ticket: 'new_ticket', bug: 'new_bug' },
      columns: [{ property: 'title', label: 'Title' }],
    } as never)
    for (const [name, label] of [
      ['ticket', 'Ticket'],
      ['bug', 'Bug'],
    ]) {
      schemaStore.entityTypes.set(name, {
        name,
        label,
        properties: { title: { type: 'string', values: null } },
      } as never)
    }
  })

  afterEach(() => {
    for (const w of mounted.splice(0)) w.unmount()
  })

  async function mountList(actions: Record<string, boolean>) {
    listRowsMock.mockResolvedValue({
      data: rows,
      meta: { total: rows.length, page: 1, per_page: 25, has_more: false },
      _actions: actions,
    } as ListResponse<Entity>)
    const wrapper = mount(withPageHeader(EntityList), {
      props: { listId },
      attachTo: document.body,
      global: { plugins: [pinia, PiniaColada] },
    })
    mounted.push(wrapper)
    await flushPromises()
    return wrapper
  }

  it('reads the rows by list id, not by type', async () => {
    const wrapper = await mountList({})
    expect(listRowsMock).toHaveBeenCalled()
    expect(listRowsMock.mock.calls[0][0]).toBe(listId)
    expect(listEntitiesMock).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('Crash on save')
    expect(wrapper.text()).toContain('Add export')
  })

  it('labels each row with its type', async () => {
    const wrapper = await mountList({})
    const labels = wrapper.findAll('[data-testid="row-type"]').map((el) => el.text())
    expect(labels).toEqual(['Bug', 'Ticket'])
  })

  it('offers a create button for each type the server allows', async () => {
    const wrapper = await mountList({ 'create:ticket': true, 'create:bug': false })
    const buttons = wrapper.findAll('[data-testid="create-type"]').map((el) => el.text())
    expect(buttons).toEqual(['Ticket'])
  })
})
