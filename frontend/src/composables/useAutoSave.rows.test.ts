// Rows properties saved as row ops (TKT-JM663OU).

import { describe, it, expect, beforeEach, afterEach, vi, type Mock } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { ref } from 'vue'
import { useEntitiesStore } from '@/stores/entities'
import { useSchemaStore } from '@/stores/schema'
import { useAutoSave, rowsChangedMessage } from './useAutoSave'
import { ApiError } from '@/api/errors'
import type { Entity, EntityType } from '@/types'
import * as entitiesApi from '@/api/entities'

vi.mock('@/api/entities', async (orig) => ({
  ...(await orig<typeof import('@/api/entities')>()),
  getEntity: vi.fn(),
}))

const LINES = [
  { key: 'a', item: 'eggs' },
  { key: 'b', item: 'milk' },
]

function harness(lines: unknown = LINES) {
  const schema = useSchemaStore()
  schema.entityTypes = new Map([
    [
      'ticket',
      {
        properties: {
          title: { type: 'string' },
          lines: { type: 'rows', rows: { max: 10, fields: { item: { type: 'string' } } } },
        },
      } as unknown as EntityType,
    ],
  ])
  const snapshot = {
    id: 'TKT-1',
    type: 'ticket',
    properties: { title: 'T', lines },
    _versions: { properties: { title: 't1', lines: 'l1' } },
  } as unknown as Entity
  const formData = ref<Record<string, unknown>>({ ...snapshot.properties })
  const applyServerProperty = vi.fn((k: string, v: unknown) => {
    formData.value[k] = v
  })
  const onError = vi.fn()
  const update = vi.spyOn(useEntitiesStore(), 'update') as unknown as Mock
  const autoSave = useAutoSave({
    target: { type: 'ticket', id: 'TKT-1' },
    debounceMs: 100,
    formData,
    contentRef: ref(''),
    inverseToCanonical: new Map(),
    buildRelationsBody: () => null,
    applyServerProperty,
    applyServerContent: () => {},
    onError,
    initialServerSnapshot: snapshot,
  })
  return { autoSave, update, applyServerProperty, onError, formData }
}

const stored = (lines: unknown, token = 'l2') =>
  ({
    id: 'TKT-1',
    type: 'ticket',
    properties: { title: 'T', lines },
    _versions: { properties: { title: 't1', lines: token } },
  }) as unknown as Entity

const invalidRowOp = () =>
  new ApiError('Row operation cannot apply', {
    kind: 'http',
    status: 422,
    problem: {
      type: 'https://rela.dev/errors/invalid_row_op',
      title: 'Row operation cannot apply',
      status: 422,
    },
    original: null,
  })

describe('useAutoSave rows', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] })
    vi.mocked(entitiesApi.getEntity).mockReset()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('sends a cell edit as an update op without a precondition', async () => {
    const h = harness()
    h.update.mockResolvedValue(stored([LINES[0], { key: 'b', item: 'oat milk' }]))
    h.autoSave.scheduleFieldSave('lines', [LINES[0], { key: 'b', item: 'oat milk' }])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update).toHaveBeenCalledTimes(1)
    expect(h.update.mock.calls[0][2]).toEqual({
      rows: { lines: [{ op: 'update', key: 'b', values: { item: 'oat milk' } }] },
    })
  })

  it('keeps other fields of the batch as properties with preconditions', async () => {
    const h = harness()
    h.update.mockResolvedValue(stored(LINES))
    h.autoSave.scheduleFieldSave('title', 'U')
    h.autoSave.scheduleFieldSave('lines', [LINES[1]])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update.mock.calls[0][2]).toEqual({
      properties: { title: 'U' },
      rows: { lines: [{ op: 'remove', key: 'a' }] },
      preconditions: { properties: { title: 't1' } },
    })
  })

  it('takes the stored value, other rows included, when the field is idle', async () => {
    const h = harness()
    const theirs = [LINES[0], { key: 'b', item: 'oat milk' }, { key: 'c', item: 'jam' }]
    h.update.mockResolvedValue(stored(theirs))
    h.autoSave.scheduleFieldSave('lines', [LINES[0], { key: 'b', item: 'oat milk' }])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.formData.value.lines).toEqual(theirs)
  })

  it('diffs a held field against what it sent, not the stored value', async () => {
    const h = harness()
    let resolve!: (e: Entity) => void
    h.update.mockReturnValueOnce(new Promise<Entity>((r) => (resolve = r)))
    const mine = [LINES[0], { key: 'b', item: 'oat milk' }]
    h.autoSave.scheduleFieldSave('lines', mine)
    await vi.advanceTimersByTimeAsync(150)
    h.autoSave.scheduleFieldSave('lines', [{ key: 'a', item: 'eggs!' }, mine[1]])
    resolve(stored([...mine, { key: 'c', item: 'jam' }]))
    h.update.mockResolvedValue(
      stored([{ key: 'a', item: 'eggs!' }, mine[1], { key: 'c', item: 'jam' }], 'l3')
    )
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update).toHaveBeenCalledTimes(2)
    expect(h.update.mock.calls[1][2]).toEqual({
      rows: { lines: [{ op: 'update', key: 'a', values: { item: 'eggs!' } }] },
    })
  })

  it('sends the whole list when a loaded row has no key', async () => {
    const h = harness([{ item: 'eggs' }])
    h.update.mockResolvedValue(stored([{ key: 'x', item: 'ham' }]))
    h.autoSave.scheduleFieldSave('lines', [{ item: 'ham' }])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update.mock.calls[0][2]).toEqual({
      properties: { lines: [{ item: 'ham' }] },
      preconditions: { properties: { lines: 'l1' } },
    })
  })

  it('retries once with the ops that still apply after invalid_row_op', async () => {
    const h = harness()
    const current = [LINES[0], { key: 'c', item: 'jam' }]
    vi.mocked(entitiesApi.getEntity).mockResolvedValue(stored(current))
    h.update
      .mockRejectedValueOnce(invalidRowOp())
      .mockResolvedValueOnce(stored([{ key: 'a', item: 'ham' }, current[1]]))
    h.autoSave.scheduleFieldSave('lines', [
      { key: 'a', item: 'ham' },
      { key: 'b', item: 'oat milk' },
    ])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update).toHaveBeenCalledTimes(2)
    expect(h.update.mock.calls[1][2]).toEqual({
      rows: { lines: [{ op: 'update', key: 'a', values: { item: 'ham' } }] },
    })
    expect(h.formData.value.lines).toEqual([{ key: 'a', item: 'ham' }, current[1]])
    expect(h.autoSave.fieldErrors.value.lines).toBeUndefined()
  })

  it('re-reads and shows the current rows with a message when the retry fails too', async () => {
    const h = harness()
    h.update.mockRejectedValue(invalidRowOp())
    const current = [
      { key: 'a', item: 'eggs' },
      { key: 'c', item: 'jam' },
    ]
    vi.mocked(entitiesApi.getEntity).mockResolvedValue(stored(current))
    h.autoSave.scheduleFieldSave('lines', [{ key: 'a', item: 'ham' }])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update).toHaveBeenCalledTimes(2)
    expect(h.formData.value.lines).toEqual(current)
    expect(h.autoSave.fieldErrors.value.lines).toBe(rowsChangedMessage())
    expect(h.onError).toHaveBeenCalledWith(
      rowsChangedMessage(),
      expect.objectContaining({ property: 'lines' })
    )

    h.update.mockReset().mockResolvedValue(stored([{ key: 'a', item: 'ham' }, current[1]]))
    h.autoSave.scheduleFieldSave('lines', [{ key: 'a', item: 'ham' }, current[1]])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update.mock.calls[0][2]).toEqual({
      rows: { lines: [{ op: 'update', key: 'a', values: { item: 'ham' } }] },
    })
  })

  it('takes the stored rows when an edit returns the list to its base', async () => {
    const h = harness()
    let resolve!: (e: Entity) => void
    h.update.mockReturnValueOnce(new Promise<Entity>((r) => (resolve = r)))
    const mine = [LINES[0], { key: 'b', item: 'oat milk' }]
    h.autoSave.scheduleFieldSave('lines', mine)
    await vi.advanceTimersByTimeAsync(150)
    h.autoSave.scheduleFieldSave('lines', [...mine])
    const theirs = [...mine, { key: 'c', item: 'jam' }]
    resolve(stored(theirs))
    await vi.advanceTimersByTimeAsync(150)
    expect(h.update).toHaveBeenCalledTimes(1)
    expect(h.formData.value.lines).toEqual(theirs)
  })

  it('keeps the usual error for another 422', async () => {
    const h = harness()
    h.update.mockRejectedValue(
      new ApiError('invalid', { kind: 'http', status: 422, original: null })
    )
    h.autoSave.scheduleFieldSave('lines', [LINES[0]])
    await vi.advanceTimersByTimeAsync(150)
    expect(entitiesApi.getEntity).not.toHaveBeenCalled()
    expect(h.autoSave.fieldErrors.value.lines).not.toBe(rowsChangedMessage())
  })
})
