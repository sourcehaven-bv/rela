import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import type { PropertyDef } from '@/types'
import type { RowIssue } from './types'
import RowsWidget from './RowsWidget.vue'

const def: PropertyDef = {
  type: 'rows',
  rows: {
    max: 3,
    fields: {
      item: { type: 'string', label: 'Item' },
      qty: { type: 'integer' },
      unit: { type: 'enum', values: ['g', 'ml'] },
      done: { type: 'boolean' },
    },
  },
}

function edit(modelValue: unknown, rowIssues?: RowIssue[]) {
  return mount(RowsWidget, {
    props: {
      modelValue,
      mode: 'edit' as const,
      propertyName: 'lines',
      propertyDef: def,
      id: 'f',
      rowIssues,
    },
  })
}

function lastEmit(w: ReturnType<typeof edit>) {
  const e = w.emitted('update:modelValue')
  return e?.[e.length - 1]?.[0]
}

const button = (w: ReturnType<typeof edit>, label: string) =>
  w.findAll('button').find((b) => (b.attributes('aria-label') ?? b.text()) === label)!

describe('RowsWidget (edit)', () => {
  it('adds a keyed empty row and starts from an empty list on a null value', async () => {
    const w = edit(null)
    await button(w, 'Add row').trigger('click')
    expect(lastEmit(w)).toEqual([{ key: expect.stringMatching(/^[a-z0-9]{12}$/) }])
  })

  it('keeps row keys through edits and shows no key column', async () => {
    const w = edit([{ key: 'r1', item: 'a' }])
    expect(w.find('.rows-raw').exists()).toBe(false)
    expect(w.findAll('th').map((h) => h.text())).not.toContain('key')
    await w.find('#f-0-item').setValue('b')
    expect(lastEmit(w)).toEqual([{ key: 'r1', item: 'b' }])
  })

  it('disables Add at max and shows the bound', () => {
    const w = edit([{}, {}, {}])
    expect(button(w, 'Add row').attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('3 of 3 rows')
  })

  it('removes and moves rows', async () => {
    const w = edit([{ item: 'a' }, { item: 'b' }])
    await button(w, 'Move row 1 down').trigger('click')
    expect(lastEmit(w)).toEqual([{ item: 'b' }, { item: 'a' }])
    await button(w, 'Remove row 1').trigger('click')
    expect(lastEmit(w)).toEqual([{ item: 'b' }])
    expect(button(w, 'Move row 1 up').attributes('disabled')).toBeDefined()
  })

  it('renders the registry widget per field and drops cleared cells', async () => {
    const w = edit([{ item: 'a', qty: 2 }])
    expect(w.find('input[type="number"]').exists()).toBe(true)
    expect(w.find('select').exists()).toBe(true)
    expect(w.find('input[type="checkbox"]').exists()).toBe(true)
    const text = w.find('#f-0-item')
    await text.setValue('b')
    expect(lastEmit(w)).toEqual([{ item: 'b', qty: 2 }])
    await text.setValue('')
    expect(lastEmit(w)).toEqual([{ qty: 2 }])
  })

  it('shows row issues at their row until the list changes', async () => {
    const w = edit(
      [{ item: 'a' }, {}],
      [
        { row: 1, field: 'item', message: 'Row 2: item is required', severity: 'warning' },
        { row: 5, message: 'Too many rows', severity: 'error' },
      ]
    )
    const issueRow = w.findAll('tbody tr')[2]
    expect(issueRow.text()).toBe('Row 2: item is required')
    expect(w.text()).toContain('Too many rows')
    await button(w, 'Remove row 2').trigger('click')
    expect(w.text()).not.toContain('Row 2: item is required')
  })
})

describe('RowsWidget (edit) after a save', () => {
  it('shows issues again when a new report arrives', async () => {
    const w = edit([{ item: 'a' }], [{ row: 0, message: 'first', severity: 'warning' }])
    await button(w, 'Add row').trigger('click')
    expect(w.text()).not.toContain('first')
    await w.setProps({ rowIssues: [{ row: 0, message: 'second', severity: 'error' }] })
    expect(w.text()).toContain('second')
  })
})

describe('RowsWidget (display)', () => {
  it('renders a table without controls and shows row issues', () => {
    const w = mount(RowsWidget, {
      props: {
        modelValue: [{ item: 'flour', qty: 200 }],
        mode: 'display' as const,
        propertyName: 'lines',
        propertyDef: def,
        rowIssues: [{ row: 0, field: 'qty', message: 'bad qty', severity: 'error' }],
      },
    })
    expect(w.find('th').text()).toBe('done')
    expect(w.text()).toContain('flour')
    expect(w.find('button').exists()).toBe(false)
    expect(w.text()).toContain('bad qty')
  })
})

describe('RowsWidget (malformed stored value)', () => {
  it.each([
    ['not a list', 'flour, eggs', 'not a list of rows'],
    ['a non-object row', [{ item: 'a' }, 'b'], 'Row 2 is not a set of fields'],
    ['more than max rows', [{}, {}, {}, {}], 'more than 3 rows'],
    ['an unknown field', [{ item: 'a', shade: 'red' }], 'unknown field "shade"'],
    ['a nested cell', [{ item: ['a'] }], 'field "item" holds more than a single value'],
  ])('shows %s read-only and never emits', (_, value, message) => {
    const w = edit(value)
    expect(w.text()).toContain(message)
    expect(w.find('pre').text()).toBe(JSON.stringify(value, null, 2))
    expect(w.find('table').exists()).toBe(false)
    expect(w.findAll('button')).toHaveLength(0)
    expect(w.emitted('update:modelValue')).toBeUndefined()
  })
})
