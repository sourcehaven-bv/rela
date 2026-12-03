import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { PiniaColada } from '@pinia/colada'
import GridView from './GridView.vue'
import { useSchemaStore } from '@/stores/schema'
import { ApiError } from '@/api/errors'
import type { RecordRow } from '@/api/records'

const api = vi.hoisted(() => ({
  getRecordTypes: vi.fn(),
  listAllEntities: vi.fn(),
  listRecordBatch: vi.fn(),
  appendRecord: vi.fn(),
  updateRecord: vi.fn(),
  deleteRecord: vi.fn(),
}))

vi.mock('@/api', async (orig) => ({
  ...(await orig<typeof import('@/api')>()),
  ...api,
}))

const MONDAY = '2026-11-23'

function hoursRow(id: string, hours: string, revision: number): RecordRow {
  return { id, type: 'hours', owner: 'P-1', ts: `${MONDAY}T00:00:00Z`, revision, fields: { hours } }
}

async function mountGrid(stored: RecordRow[], people = [{ id: 'P-1', name: 'Ann' }]) {
  const schema = useSchemaStore()
  schema.grids.set('week', { records: 'hours', value: 'hours', owners: 'people' } as never)
  schema.lists.set('people', { entity: 'person', title: 'People', columns: [] } as never)
  api.getRecordTypes.mockResolvedValue([
    { key: 'hours', mutable: true, fields: { hours: { type: 'decimal', scale: 2 } } },
  ])
  api.listAllEntities.mockResolvedValue({
    data: people.map((p) => ({
      id: p.id,
      type: 'person',
      properties: { name: p.name },
      relations: {},
    })),
  })
  api.listRecordBatch.mockResolvedValue({ records: stored })
  const wrapper = mount(GridView, {
    props: { id: 'week' },
    attachTo: document.body,
    global: { plugins: [pinia, PiniaColada] },
  })
  await flushPromises()
  return wrapper
}

function mondayCell(wrapper: Awaited<ReturnType<typeof mountGrid>>) {
  return wrapper.get('input[data-r="0"][data-c="0"]')
}

function conflict(): ApiError {
  return new ApiError('stale', { kind: 'http', status: 409, original: null } as never)
}

let pinia: ReturnType<typeof createPinia>

beforeEach(() => {
  pinia = createPinia()
  setActivePinia(pinia)
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-11-25T12:00:00Z'))
  Object.values(api).forEach((m) => m.mockReset())
})

afterEach(() => {
  vi.useRealTimers()
  document.body.innerHTML = ''
})

describe('GridView saves', () => {
  it('appends once when Enter and the blur after it both commit a new cell', async () => {
    const wrapper = await mountGrid([])
    let finish: (row: RecordRow) => void = () => {}
    api.appendRecord.mockReturnValue(new Promise<RecordRow>((res) => (finish = res)))

    const cell = mondayCell(wrapper)
    await cell.setValue('6')
    await cell.trigger('keydown', { key: 'Enter' })
    await cell.trigger('blur')
    finish(hoursRow('r1', '6', 0))
    await flushPromises()

    expect(api.appendRecord).toHaveBeenCalledTimes(1)
    expect(api.appendRecord).toHaveBeenCalledWith('hours', {
      owner: 'P-1',
      ts: `${MONDAY}T00:00:00Z`,
      fields: { hours: '6' },
    })
    expect(api.updateRecord).not.toHaveBeenCalled()
    expect((mondayCell(wrapper).element as HTMLInputElement).value).toBe('6')
  })
})

describe('GridView conflicts', () => {
  async function conflicted(people?: { id: string; name: string }[]) {
    const wrapper = await mountGrid([hoursRow('r1', '4', 1)], people)
    api.updateRecord.mockRejectedValueOnce(conflict())
    api.listRecordBatch.mockResolvedValueOnce({ records: [hoursRow('r1', '5', 2)] })
    const cell = mondayCell(wrapper)
    await cell.setValue('6')
    await cell.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    return wrapper
  }

  it('re-reads the cell and shows the other value, keeping the typed one', async () => {
    const wrapper = await conflicted()
    expect(api.listRecordBatch).toHaveBeenLastCalledWith(
      'hours',
      ['P-1'],
      `${MONDAY}T00:00:00Z`,
      '2026-11-24T00:00:00Z'
    )
    expect(wrapper.get('[data-testid="grid-theirs"]').text()).toContain('5')
    expect((mondayCell(wrapper).element as HTMLInputElement).value).toBe('6')
  })

  it('saves over the other value with its revision on Enter', async () => {
    const wrapper = await conflicted()
    api.updateRecord.mockResolvedValueOnce(hoursRow('r1', '6', 3))
    await mondayCell(wrapper).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(api.updateRecord).toHaveBeenLastCalledWith('hours', 'r1', 2, { hours: '6' })
    expect(wrapper.find('[data-testid="grid-theirs"]').exists()).toBe(false)
  })

  it('saves nothing when the cell is left by blur or arrow key', async () => {
    const wrapper = await conflicted([
      { id: 'P-1', name: 'Ann' },
      { id: 'P-2', name: 'Bob' },
    ])
    await mondayCell(wrapper).trigger('keydown', { key: 'ArrowDown' })
    await mondayCell(wrapper).trigger('blur')
    await flushPromises()
    expect(api.updateRecord).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-testid="grid-theirs"]').text()).toContain('5')
    expect((mondayCell(wrapper).element as HTMLInputElement).value).toBe('6')
  })

  it('still saves nothing on blur after a failed Enter', async () => {
    const wrapper = await conflicted()
    await mondayCell(wrapper).setValue('abc')
    await mondayCell(wrapper).trigger('keydown', { key: 'Enter' })
    await flushPromises()
    await mondayCell(wrapper).setValue('7')
    await mondayCell(wrapper).trigger('blur')
    await flushPromises()
    expect(api.updateRecord).toHaveBeenCalledTimes(1)
  })

  it('takes the other value on Escape', async () => {
    const wrapper = await conflicted()
    await mondayCell(wrapper).trigger('keydown', { key: 'Escape' })
    expect((mondayCell(wrapper).element as HTMLInputElement).value).toBe('5')
    expect(wrapper.find('[data-testid="grid-theirs"]').exists()).toBe(false)
  })
})

describe('GridView appends', () => {
  it('does not append into a cell someone else filled since the load', async () => {
    const wrapper = await mountGrid([])
    api.listRecordBatch.mockResolvedValueOnce({ records: [hoursRow('r9', '8', 0)] })
    const cell = mondayCell(wrapper)
    await cell.setValue('8')
    await cell.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(api.appendRecord).not.toHaveBeenCalled()
    expect(wrapper.get('[data-testid="grid-theirs"]').text()).toContain('8')
  })
})

describe('GridView loads', () => {
  it('shows owners a hundred at a time, within the batch cap', async () => {
    const people = Array.from({ length: 150 }, (_, i) => ({ id: `P-${i}`, name: `N${i}` }))
    const wrapper = await mountGrid([], people)
    expect(api.listRecordBatch.mock.lastCall?.[1]).toHaveLength(100)
    expect(wrapper.findAll('tbody tr')).toHaveLength(100)
    const next = wrapper.findAll('button').find((b) => b.text() === 'Next owners')
    await next?.trigger('click')
    await flushPromises()
    expect(api.listRecordBatch.mock.lastCall?.[1]).toEqual(people.slice(100).map((p) => p.id))
    expect(wrapper.findAll('tbody tr')).toHaveLength(50)
  })

  it('clears a failed load once a later one succeeds', async () => {
    const wrapper = await mountGrid([])
    api.listRecordBatch.mockRejectedValueOnce(new Error('bad gateway'))
    await wrapper
      .findAll('button')
      .find((b) => b.text() === 'Next week')
      ?.trigger('click')
    await flushPromises()
    expect(wrapper.find('table').exists()).toBe(false)
    await wrapper
      .findAll('button')
      .find((b) => b.text() === 'Previous week')
      ?.trigger('click')
    await flushPromises()
    expect(wrapper.find('table').exists()).toBe(true)
  })

  it('makes a truncated week read-only', async () => {
    const wrapper = await mountGrid([])
    api.listRecordBatch.mockResolvedValue({ records: [], truncated: true })
    await wrapper
      .findAll('button')
      .find((b) => b.text() === 'Next week')
      ?.trigger('click')
    await flushPromises()
    expect(mondayCell(wrapper).attributes('readonly')).toBeDefined()
  })
})
