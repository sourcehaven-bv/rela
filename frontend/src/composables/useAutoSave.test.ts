// Unit tests for useAutoSave (TKT-E6094).
//
// Mocks `entitiesStore.update` at the store level (Pinia) so we drive
// PATCH timing with fake timers. The composable's relations channel,
// commitImmediately, and warning categorization paths are all covered.

import { describe, it, expect, beforeEach, afterEach, vi, type Mock } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { ref } from 'vue'
import { useEntitiesStore } from '@/stores/entities'
import { useAutoSave, type AutoSaveOptions, type AutoSaveWarning } from './useAutoSave'
import { ApiError } from '@/api/errors'
import type { Entity } from '@/types'

interface Harness {
  formData: ReturnType<typeof ref<Record<string, unknown>>>
  contentRef: ReturnType<typeof ref<string>>
  applyServerProperty: Mock
  applyServerContent: Mock
  onError: Mock
  buildRelationsBody: Mock
  updateMock: Mock
  autoSave: ReturnType<typeof useAutoSave>
}

function makeHarness(
  initial: Record<string, unknown> = {},
  overrides: Partial<AutoSaveOptions> = {}
): Harness {
  const formData = ref<Record<string, unknown>>({ ...initial })
  const contentRef = ref('')
  const applyServerProperty = vi.fn((prop: string, value: unknown) => {
    if (value === undefined) {
      delete (formData.value as Record<string, unknown>)[prop]
    } else {
      ;(formData.value as Record<string, unknown>)[prop] = value
    }
  })
  const applyServerContent = vi.fn((c: string) => {
    contentRef.value = c
  })
  const onError = vi.fn()
  const buildRelationsBody = vi.fn(() => null)
  const opts: AutoSaveOptions = {
    target: { type: 'ticket', id: 'TKT-001' },
    debounceMs: 100,
    dirtyWindowMs: 200,
    formData,
    contentRef,
    inverseToCanonical: new Map(),
    buildRelationsBody,
    applyServerProperty,
    applyServerContent,
    onError,
    ...overrides,
  }
  const store = useEntitiesStore()
  const updateMock = vi.spyOn(store, 'update').mockResolvedValue({
    id: 'TKT-001',
    type: 'ticket',
    properties: {},
  } as Entity) as unknown as Mock

  const autoSave = useAutoSave(opts)
  autoSave.recordServerSnapshot({
    id: 'TKT-001',
    type: 'ticket',
    properties: { ...initial },
  } as Entity)

  return {
    formData,
    contentRef,
    applyServerProperty,
    applyServerContent,
    onError,
    buildRelationsBody,
    updateMock,
    autoSave,
  }
}

describe('useAutoSave', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout', 'Date'] })
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('AC1: per-property PATCH carries only the changed property', async () => {
    const h = makeHarness({ title: 'Original', status: 'open' })
    h.autoSave.scheduleFieldSave('status', 'closed')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock).toHaveBeenCalledWith(
      'ticket',
      'TKT-001',
      { properties: { status: 'closed' } },
      undefined,
      expect.any(AbortSignal)
    )
  })

  it('AC2: properties_unset wire shape for clear', async () => {
    const h = makeHarness({ title: 'Original' })
    h.autoSave.scheduleUnset('title')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock).toHaveBeenCalledWith(
      'ticket',
      'TKT-001',
      { properties_unset: ['title'] },
      undefined,
      expect.any(AbortSignal)
    )
  })

  // BUG-FB0LN8: the clear-confirm decline path needs to drop a staged write
  // WITHOUT revertField's form-state restore — the caller owns the restore and
  // knows the exact value, where revertField would apply its own (possibly
  // staler) lastSeenServer baseline.
  it('cancelPendingField drops a staged write before it fires', async () => {
    const h = makeHarness({ title: 'Original' })
    h.autoSave.scheduleFieldSave('title', 'Changed')
    expect(h.autoSave.cancelPendingField('title')).toBe(true)
    await vi.advanceTimersByTimeAsync(500)
    expect(h.updateMock).not.toHaveBeenCalled()
  })

  it('cancelPendingField does not touch form state', async () => {
    const h = makeHarness({ title: 'Original' })
    h.autoSave.scheduleFieldSave('title', 'Changed')
    h.autoSave.cancelPendingField('title')
    await vi.advanceTimersByTimeAsync(500)
    // revertField would have pushed the server baseline back into the form via
    // applyServerProperty. cancelPendingField must leave the restore to the
    // caller, who knows the correct value.
    expect(h.applyServerProperty).not.toHaveBeenCalled()
  })

  it('cancelPendingField reports false once the write has already fired', async () => {
    const h = makeHarness({ title: 'Original' })
    h.autoSave.scheduleFieldSave('title', 'Changed')
    await vi.advanceTimersByTimeAsync(500)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    // Nothing left to cancel — the caller must re-save the old value instead.
    expect(h.autoSave.cancelPendingField('title')).toBe(false)
  })

  it('AC3: rapid edits coalesce to one PATCH with the latest value', async () => {
    const h = makeHarness({ title: 'Original' })
    h.autoSave.scheduleFieldSave('title', 'a')
    await vi.advanceTimersByTimeAsync(20)
    h.autoSave.scheduleFieldSave('title', 'ab')
    await vi.advanceTimersByTimeAsync(20)
    h.autoSave.scheduleFieldSave('title', 'abc')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock.mock.calls[0][2]).toEqual({ properties: { title: 'abc' } })
  })

  it('AC5: content edit fires content patch after debounce', async () => {
    const h = makeHarness({})
    h.autoSave.scheduleContentSave('new body')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock.mock.calls[0][2]).toEqual({ content: 'new body' })
  })

  it('AC4: two edits to different fields serialize through the FIFO queue', async () => {
    const h = makeHarness({ a: 'x', b: 'y' })
    h.autoSave.scheduleFieldSave('a', 'A')
    await vi.advanceTimersByTimeAsync(50)
    h.autoSave.scheduleFieldSave('b', 'B')
    await vi.advanceTimersByTimeAsync(250)
    expect(h.updateMock).toHaveBeenCalledTimes(2)
    const order = h.updateMock.mock.calls.map(
      (c) => Object.keys((c[2] as { properties: object }).properties)[0]
    )
    expect(order).toEqual(['a', 'b'])
  })

  // TKT-7S5735 AC4. Merging is a correctness property, not an optimization:
  // an accepted clear_when_hidden decision is a set of changes the user
  // approved together (the trigger's value + the unset of what it hid).
  // Emitting them separately leaves a window holding a state nobody approved,
  // and if the second request fails, that state persists.
  describe('AC4: merging properties into one patch', () => {
    it('merges two properties edited within one debounce window', async () => {
      const h = makeHarness({ a: 'x', b: 'y' })
      h.autoSave.scheduleFieldSave('a', 'A')
      h.autoSave.scheduleFieldSave('b', 'B')
      await vi.advanceTimersByTimeAsync(250)

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      expect((h.updateMock.mock.calls[0][2] as { properties: object }).properties).toEqual({
        a: 'A',
        b: 'B',
      })
    })

    it('merges a set and an unset of DIFFERENT properties into one patch', async () => {
      const h = makeHarness({ route: 'aanbesteding', deadline: '2026-09-15' })
      h.autoSave.scheduleFieldSave('route', 'onderhands')
      h.autoSave.scheduleUnset('deadline')
      await vi.advanceTimersByTimeAsync(250)

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      const patch = h.updateMock.mock.calls[0][2] as {
        properties?: Record<string, unknown>
        properties_unset?: string[]
      }
      expect(patch.properties).toEqual({ route: 'onderhands' })
      expect(patch.properties_unset).toEqual(['deadline'])
    })

    // AC3. `pending` is keyed by property and holds ONE entry, so the later
    // schedule replaces the earlier — a property can never appear in both
    // `properties` and `properties_unset` of the same patch.
    it('resolves a set then unset of the SAME property to the unset alone', async () => {
      const h = makeHarness({ a: 'x' })
      h.autoSave.scheduleFieldSave('a', 'A')
      h.autoSave.scheduleUnset('a')
      await vi.advanceTimersByTimeAsync(250)

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      const patch = h.updateMock.mock.calls[0][2] as {
        properties?: Record<string, unknown>
        properties_unset?: string[]
      }
      expect(patch.properties_unset).toEqual(['a'])
      expect(patch.properties?.a).toBeUndefined()
    })

    it('resolves an unset then set of the SAME property to the set alone', async () => {
      const h = makeHarness({ a: 'x' })
      h.autoSave.scheduleUnset('a')
      h.autoSave.scheduleFieldSave('a', 'A')
      await vi.advanceTimersByTimeAsync(250)

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      const patch = h.updateMock.mock.calls[0][2] as {
        properties?: Record<string, unknown>
        properties_unset?: string[]
      }
      expect(patch.properties).toEqual({ a: 'A' })
      expect(patch.properties_unset).toBeUndefined()
    })

    // A batch in which every entry is a no-op must send NOTHING — not an empty
    // {properties:{}} patch, which would be a new write where the unbatched
    // code made none.
    it('sends no request when every property in the batch is a no-op', async () => {
      const h = makeHarness({ a: 'x', b: 'y' })
      h.autoSave.recordServerSnapshot({
        id: 'TKT-001',
        type: 'ticket',
        properties: { a: 'x', b: 'y' },
      } as never)
      h.autoSave.scheduleFieldSave('a', 'x') // same as server
      h.autoSave.scheduleFieldSave('b', 'y') // same as server
      await vi.advanceTimersByTimeAsync(250)

      expect(h.updateMock).not.toHaveBeenCalled()
    })

    it('sends only the live property when part of a batch is a no-op', async () => {
      const h = makeHarness({ a: 'x', b: 'y' })
      h.autoSave.recordServerSnapshot({
        id: 'TKT-001',
        type: 'ticket',
        properties: { a: 'x', b: 'y' },
      } as never)
      h.autoSave.scheduleFieldSave('a', 'x') // no-op
      h.autoSave.scheduleFieldSave('b', 'CHANGED')
      await vi.advanceTimersByTimeAsync(250)

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      expect((h.updateMock.mock.calls[0][2] as { properties: object }).properties).toEqual({
        b: 'CHANGED',
      })
    })

    // A property still absorbing keystrokes is NOT ripe. Pulling it into an
    // earlier batch would defeat the debounce it is waiting on.
    it('does not pull in a property whose debounce is still running', async () => {
      const h = makeHarness({ a: 'x', b: 'y' })
      h.autoSave.scheduleFieldSave('a', 'A')
      await vi.advanceTimersByTimeAsync(80) // a is nearly ripe
      h.autoSave.scheduleFieldSave('b', 'B') // b's window just started
      await vi.advanceTimersByTimeAsync(40) // a fires, b still has ~60ms

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      expect((h.updateMock.mock.calls[0][2] as { properties: object }).properties).toEqual({
        a: 'A',
      })
    })

    // The accepted cost of atomicity: one failure marks every field in the
    // batch, because the request either applied or it did not.
    it('attributes a batch failure to every property in it', async () => {
      const h = makeHarness({ a: 'x', b: 'y' })
      h.updateMock.mockRejectedValueOnce(new Error('boom'))
      h.autoSave.scheduleFieldSave('a', 'A')
      h.autoSave.scheduleFieldSave('b', 'B')
      await vi.advanceTimersByTimeAsync(250)

      expect(h.autoSave.fieldErrors.value.a).toBeTruthy()
      expect(h.autoSave.fieldErrors.value.b).toBeTruthy()
    })

    it('commitImmediately flushes every ripe property in one patch', async () => {
      const h = makeHarness({ a: 'x', b: 'y' })
      h.autoSave.scheduleFieldSave('a', 'A')
      h.autoSave.scheduleFieldSave('b', 'B')
      await h.autoSave.commitImmediately()

      expect(h.updateMock).toHaveBeenCalledTimes(1)
      expect((h.updateMock.mock.calls[0][2] as { properties: object }).properties).toEqual({
        a: 'A',
        b: 'B',
      })
    })
  })

  it('AC-R1: scheduleRelationsChange fires a relations-only PATCH', async () => {
    const h = makeHarness({})
    h.buildRelationsBody.mockReturnValue({
      tagged: { data: [{ type: 'label', id: 'L-1' }] },
    })
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock.mock.calls[0][2]).toEqual({
      relations: { tagged: { data: [{ type: 'label', id: 'L-1' }] } },
    })
  })

  // A relations body is a delta against what earlier saves confirmed, so it
  // is built when it is sent, and only an accepted body is confirmed.
  it('confirms a relations body only once the server accepts it', async () => {
    const onRelationsSaved = vi.fn()
    const h = makeHarness({}, { onRelationsSaved })
    const body = { tagged: { add: [{ type: 'label', id: 'L-1' }] } }
    h.buildRelationsBody.mockReturnValue(body)
    h.updateMock.mockRejectedValueOnce(new Error('offline'))
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(onRelationsSaved).not.toHaveBeenCalled()

    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(onRelationsSaved).toHaveBeenCalledWith(body)
  })

  it('builds a queued relations body after the save ahead of it lands', async () => {
    const h = makeHarness({ title: 'x' })
    let release!: () => void
    h.updateMock.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          release = () => resolve({ id: 'TKT-001', type: 'ticket', properties: {} })
        })
    )
    h.autoSave.scheduleFieldSave('title', 'y')
    await vi.advanceTimersByTimeAsync(150)
    h.buildRelationsBody.mockReturnValue({ tagged: { remove: [{ id: 'L-1' }] } })
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(h.buildRelationsBody).not.toHaveBeenCalled()

    release()
    await vi.advanceTimersByTimeAsync(1000)
    expect(h.buildRelationsBody).toHaveBeenCalledTimes(1)
  })

  it('AC-R2: pristine relations Map produces no PATCH', async () => {
    const h = makeHarness({})
    h.buildRelationsBody.mockReturnValue(null)
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).not.toHaveBeenCalled()
  })

  it('AC-R3: property + relation edit bundle into ONE PATCH', async () => {
    const h = makeHarness({ title: 'x' })
    h.buildRelationsBody.mockReturnValue({
      tagged: { data: [{ type: 'label', id: 'L-1' }] },
    })
    h.autoSave.scheduleFieldSave('title', 'updated')
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock.mock.calls[0][2]).toEqual({
      properties: { title: 'updated' },
      relations: { tagged: { data: [{ type: 'label', id: 'L-1' }] } },
    })
  })

  it('warnings under /properties/<field> route to fieldWarnings', async () => {
    const warning: AutoSaveWarning = {
      code: 'property_value_invalid',
      path: '/properties/status',
      detail: 'not in enum',
    }
    const h = makeHarness({ title: 'x' })
    h.updateMock.mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
      warnings: [warning],
    } as Entity)
    h.autoSave.scheduleFieldSave('status', 'bogus')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.autoSave.fieldWarnings.value.status).toMatchObject({ code: 'property_value_invalid' })
  })

  it('routes row pointers to rowIssues and clears them on the next save', async () => {
    const h = makeHarness({ title: 'x' })
    h.updateMock.mockRejectedValueOnce(
      new ApiError('invalid', {
        kind: 'http',
        status: 422,
        problem: {
          type: 'validation_failed',
          title: 'invalid',
          status: 422,
          errors: [
            {
              source: { pointer: '/properties/lines/1' },
              code: 'invalid_rows',
              detail: 'Row 2 bad',
            },
          ],
        },
        original: null,
      })
    )
    h.autoSave.scheduleFieldSave('lines', [{}, { x: 1 }])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.autoSave.rowIssues.value.lines).toEqual([
      { row: 1, field: undefined, message: 'Row 2 bad', severity: 'error' },
    ])

    h.updateMock.mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
      warnings: [
        {
          code: 'property_required',
          path: '/properties/lines/0/item',
          detail: 'Row 1: item is required',
        },
      ],
    } as Entity)
    h.autoSave.scheduleFieldSave('lines', [{}])
    await vi.advanceTimersByTimeAsync(150)
    expect(h.autoSave.rowIssues.value.lines).toEqual([
      { row: 0, field: 'item', message: 'Row 1: item is required', severity: 'warning' },
    ])

    h.autoSave.scheduleFieldSave('title', 'y')
    await vi.advanceTimersByTimeAsync(150)
    h.autoSave.scheduleFieldSave('title', 'z')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.autoSave.rowIssues.value.lines).toHaveLength(1)
    expect(h.autoSave.fieldWarnings.value.lines).toBeUndefined()
  })

  it('warnings under /relations/<inverse-key> with direction:incoming map to canonical widget id', async () => {
    const warning: AutoSaveWarning = {
      code: 'unknown_meta_key',
      path: '/relations/blockedBy/data/0/meta/severity',
      detail: 'unknown meta',
      direction: 'incoming',
    }
    const inverseToCanonical = new Map([['blockedBy', 'blocks']])
    const h = makeHarness({}, { inverseToCanonical })
    h.updateMock.mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
      warnings: [warning],
    } as Entity)
    h.buildRelationsBody.mockReturnValue({
      blockedBy: { data: [{ type: 'ticket', id: 'T-1', meta: { severity: 'x' } }] },
    })
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    expect(h.autoSave.relationWarnings.value['blocks-incoming']).toMatchObject({
      code: 'unknown_meta_key',
    })
  })

  it('422 on a property surfaces fieldError; other fields keep working', async () => {
    const h = makeHarness({ title: 'x' })
    h.updateMock.mockRejectedValueOnce(
      new ApiError('invalid value', { kind: 'http', status: 422, original: null })
    )
    h.autoSave.scheduleFieldSave('title', 'bad')
    await vi.advanceTimersByTimeAsync(150)
    await vi.runOnlyPendingTimersAsync()
    expect(h.autoSave.fieldErrors.value.title).toBe('invalid value')
    // Second save resets the mock to default (no error).
    h.updateMock.mockResolvedValueOnce({ id: 'TKT-001', type: 'ticket', properties: {} } as Entity)
    h.autoSave.scheduleFieldSave('title', 'better')
    await vi.advanceTimersByTimeAsync(150)
    // First save's error should be cleared after the successful retry.
    expect(h.autoSave.fieldErrors.value.title).toBeUndefined()
  })

  it('commitImmediately resolves with settled:true on a quiet queue', async () => {
    const h = makeHarness({})
    const p = h.autoSave.commitImmediately()
    await vi.advanceTimersByTimeAsync(0)
    await expect(p).resolves.toEqual({ settled: true })
  })

  it('commitImmediately flushes pending timers and waits for the chain', async () => {
    const h = makeHarness({ title: 'x' })
    h.autoSave.scheduleFieldSave('title', 'changed')
    const p = h.autoSave.commitImmediately()
    await vi.advanceTimersByTimeAsync(150)
    const result = await p
    expect(result.settled).toBe(true)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
  })

  it('no-op suppression: setting a property back to the last-seen value emits no PATCH', async () => {
    const h = makeHarness({ status: 'open' })
    h.autoSave.scheduleFieldSave('status', 'open')
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).not.toHaveBeenCalled()
  })

  it('mergeServerResponse skips dirty fields and updates lastSeenServer', async () => {
    const h = makeHarness({ title: 'old' })
    h.autoSave.scheduleFieldSave('title', 'user-typed')
    // SSE-style merge arrives while user is still typing.
    h.autoSave.mergeServerResponse({
      id: 'TKT-001',
      type: 'ticket',
      properties: { title: 'server-changed', status: 'new' },
    } as Entity)
    // Dirty field is preserved.
    expect(h.applyServerProperty).not.toHaveBeenCalledWith('title', 'server-changed')
    // Non-dirty new field applied.
    expect(h.applyServerProperty).toHaveBeenCalledWith('status', 'new')
  })

  // ---- TKT-IHC7A ----------------------------------------------------------

  it('IHC7A AC1: fieldDebounceMs and contentDebounceMs fire independently', async () => {
    const h = makeHarness({ title: 'orig' }, { fieldDebounceMs: 800, contentDebounceMs: 100 })
    h.autoSave.scheduleFieldSave('title', 'field-edit')
    h.autoSave.scheduleContentSave('content-edit')
    // Content fires first (100ms), field still pending.
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock.mock.calls[0][2]).toEqual({ content: 'content-edit' })
    // Field fires later (800ms total).
    await vi.advanceTimersByTimeAsync(800)
    expect(h.updateMock).toHaveBeenCalledTimes(2)
    expect(h.updateMock.mock.calls[1][2]).toEqual({ properties: { title: 'field-edit' } })
  })

  it('IHC7A AC1: per-channel debounce overrides legacy debounceMs', async () => {
    const h = makeHarness({ title: 'orig' }, { debounceMs: 800, contentDebounceMs: 100 })
    h.autoSave.scheduleFieldSave('title', 'A')
    h.autoSave.scheduleContentSave('B')
    // Only content fires at 150ms; field still bound to legacy 800ms.
    await vi.advanceTimersByTimeAsync(150)
    expect(h.updateMock).toHaveBeenCalledTimes(1)
    expect(h.updateMock.mock.calls[0][2]).toEqual({ content: 'B' })
  })

  it('IHC7A AC2: initialServerSnapshot seeds the no-op baseline', async () => {
    // Override the makeHarness default snapshot by passing
    // initialServerSnapshot AND skipping the post-construct recordSnapshot.
    const formData = ref<Record<string, unknown>>({ title: 'seeded' })
    const contentRef = ref('')
    const apply = vi.fn()
    const seed = {
      id: 'TKT-001',
      type: 'ticket',
      properties: { title: 'seeded' },
    } satisfies Partial<Entity>
    const opts: AutoSaveOptions = {
      target: { type: 'ticket', id: 'TKT-001' },
      debounceMs: 100,
      dirtyWindowMs: 200,
      formData,
      contentRef,
      inverseToCanonical: new Map(),
      buildRelationsBody: () => null,
      applyServerProperty: apply,
      applyServerContent: vi.fn(),
      onError: vi.fn(),
      initialServerSnapshot: seed as Entity,
    }
    const store = useEntitiesStore()
    const updateMock = vi.spyOn(store, 'update').mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
    } as Entity)
    const auto = useAutoSave(opts)
    // Same value as the seed — should be suppressed as a no-op.
    auto.scheduleFieldSave('title', 'seeded')
    await vi.advanceTimersByTimeAsync(150)
    expect(updateMock).not.toHaveBeenCalled()
  })

  it('IHC7A AC2: later recordServerSnapshot fully replaces the initial seed', async () => {
    const formData = ref<Record<string, unknown>>({ title: 'seeded' })
    const seed = {
      id: 'TKT-001',
      type: 'ticket',
      properties: { title: 'seeded', stale: 'gone-after-replace' },
    } satisfies Partial<Entity>
    const opts: AutoSaveOptions = {
      target: { type: 'ticket', id: 'TKT-001' },
      debounceMs: 100,
      formData,
      contentRef: ref(''),
      inverseToCanonical: new Map(),
      buildRelationsBody: () => null,
      applyServerProperty: vi.fn(),
      applyServerContent: vi.fn(),
      onError: vi.fn(),
      initialServerSnapshot: seed as Entity,
    }
    const store = useEntitiesStore()
    const updateMock = vi.spyOn(store, 'update').mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
    } as Entity)
    const auto = useAutoSave(opts)
    // Replace the seed entirely — `stale` is no longer the baseline.
    auto.recordServerSnapshot({
      id: 'TKT-001',
      type: 'ticket',
      properties: { title: 'fresh' },
    } as Entity)
    // Writing 'gone-after-replace' to `stale` is NOT a no-op now that
    // the key was cleared from lastSeenServer.
    auto.scheduleFieldSave('stale', 'gone-after-replace')
    await vi.advanceTimersByTimeAsync(150)
    expect(updateMock).toHaveBeenCalledTimes(1)
  })

  it('IHC7A AC3: disabled channels throw on schedule*', () => {
    const formData = ref<Record<string, unknown>>({})
    const opts: AutoSaveOptions = {
      target: { type: 'ticket', id: 'TKT-001' },
      debounceMs: 100,
      formData,
      contentRef: ref(''),
      inverseToCanonical: new Map(),
      buildRelationsBody: () => null,
      applyServerProperty: vi.fn(),
      applyServerContent: vi.fn(),
      onError: vi.fn(),
      disablePropertyChannel: true,
      disableRelationsChannel: true,
    }
    const auto = useAutoSave(opts)
    expect(() => auto.scheduleFieldSave('title', 'x')).toThrow(/property channel is disabled/)
    expect(() => auto.scheduleUnset('title')).toThrow(/property channel is disabled/)
    expect(() => auto.scheduleRelationsChange()).toThrow(/relations channel is disabled/)
    // Content channel is enabled here — must not throw.
    expect(() => auto.scheduleContentSave('hi')).not.toThrow()
  })

  it('IHC7A AC3: mergeServerResponse skips apply* on disabled channels but updates baseline', async () => {
    const apply = vi.fn()
    const applyContent = vi.fn()
    const opts: AutoSaveOptions = {
      target: { type: 'ticket', id: 'TKT-001' },
      debounceMs: 100,
      formData: ref<Record<string, unknown>>({}),
      contentRef: ref(''),
      inverseToCanonical: new Map(),
      buildRelationsBody: () => null,
      applyServerProperty: apply,
      applyServerContent: applyContent,
      onError: vi.fn(),
      disablePropertyChannel: true,
    }
    const store = useEntitiesStore()
    vi.spyOn(store, 'update').mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
    } as Entity)
    const auto = useAutoSave(opts)
    auto.mergeServerResponse({
      id: 'TKT-001',
      type: 'ticket',
      properties: { title: 'server-set' },
      content: 'server-content',
    } as Entity)
    // Property apply must not have fired.
    expect(apply).not.toHaveBeenCalled()
    // Content apply must have fired (channel enabled).
    expect(applyContent).toHaveBeenCalledWith('server-content', 'stored')
  })

  it('IHC7A AC3: commitImmediately is a no-op on disabled channels', async () => {
    const opts: AutoSaveOptions = {
      target: { type: 'ticket', id: 'TKT-001' },
      debounceMs: 100,
      formData: ref<Record<string, unknown>>({}),
      contentRef: ref(''),
      inverseToCanonical: new Map(),
      buildRelationsBody: () => null,
      applyServerProperty: vi.fn(),
      applyServerContent: vi.fn(),
      onError: vi.fn(),
      disablePropertyChannel: true,
      disableContentChannel: true,
      disableRelationsChannel: true,
    }
    const store = useEntitiesStore()
    const updateMock = vi.spyOn(store, 'update').mockResolvedValue({
      id: 'TKT-001',
      type: 'ticket',
      properties: {},
    } as Entity)
    const auto = useAutoSave(opts)
    const result = await auto.commitImmediately(1000)
    expect(result.settled).toBe(true)
    expect(updateMock).not.toHaveBeenCalled()
  })

  // ---- TKT-IHC7B: onError structured info ---------------------------------

  it('IHC7B: onError receives { status, property, channel } on property-channel failure', async () => {
    const h = makeHarness({ title: 'x' })
    h.updateMock.mockRejectedValueOnce(
      new ApiError('forbidden', { kind: 'http', status: 403, original: null })
    )
    h.autoSave.scheduleFieldSave('title', 'bad')
    await vi.advanceTimersByTimeAsync(150)
    await vi.runOnlyPendingTimersAsync()
    expect(h.onError).toHaveBeenCalledWith('forbidden', {
      status: 403,
      property: 'title',
      channel: 'property',
    })
  })

  it('IHC7B: onError carries channel:"content" on content-channel failure', async () => {
    const h = makeHarness({})
    h.updateMock.mockRejectedValueOnce(
      new ApiError('too large', { kind: 'http', status: 413, original: null })
    )
    h.autoSave.scheduleContentSave('big body')
    await vi.advanceTimersByTimeAsync(150)
    await vi.runOnlyPendingTimersAsync()
    expect(h.onError).toHaveBeenCalledWith('too large', {
      status: 413,
      channel: 'content',
    })
  })

  it('IHC7B: onError carries channel:"relations" on relations-channel failure', async () => {
    const h = makeHarness({})
    h.buildRelationsBody.mockReturnValueOnce({
      blocks: { data: [{ id: 'TKT-002', type: 'ticket' }] },
    })
    h.updateMock.mockRejectedValueOnce(
      new ApiError('cycle', { kind: 'http', status: 409, original: null })
    )
    h.autoSave.scheduleRelationsChange()
    await vi.advanceTimersByTimeAsync(150)
    await vi.runOnlyPendingTimersAsync()
    expect(h.onError).toHaveBeenCalledWith('cycle', {
      status: 409,
      channel: 'relations',
    })
  })
})
