import { describe, expect, it } from 'vitest'
import { diffRows, newRowKey, pruneRowOps, rowKey, type RowOp } from './rowOps'

type Row = Record<string, unknown>

// applyOps mirrors internal/entitymanager/rowops.go, so a diff can be checked
// by applying it to the base.
function applyOps(base: Row[], ops: RowOp[]): Row[] {
  let rows = base.map((r) => ({ ...r }))
  const at = (k?: string) => rows.findIndex((r) => r.key === k)
  for (const op of ops) {
    expect(op.values && 'key' in op.values).toBeFalsy()
    if (op.op === 'remove') {
      const i = at(op.key)
      if (i < 0) throw new Error(`no row ${op.key}`)
      rows = rows.filter((_, j) => j !== i)
    } else if (op.op === 'update') {
      const i = at(op.key)
      if (i < 0) throw new Error(`no row ${op.key}`)
      for (const [k, v] of Object.entries(op.values ?? {})) {
        if (v === null) delete rows[i][k]
        else rows[i][k] = v
      }
    } else {
      if (at(op.key) >= 0) throw new Error(`key ${op.key} in use`)
      const row: Row = { key: op.key }
      for (const [k, v] of Object.entries(op.values ?? {})) if (v !== null) row[k] = v
      const pos = op.before ? at(op.before) : rows.length
      if (pos < 0) throw new Error(`no row ${op.before}`)
      rows.splice(pos, 0, row)
    }
  }
  return rows
}

const r = (key: string, cells: Row = {}) => ({ key, ...cells })

describe('diffRows', () => {
  const cases: Array<{ name: string; base: Row[]; local: Row[]; ops?: RowOp[] }> = [
    { name: 'no change', base: [r('a', { x: 1 })], local: [r('a', { x: 1 })], ops: [] },
    {
      name: 'cell change',
      base: [r('a', { x: 1 }), r('b', { x: 2 })],
      local: [r('a', { x: 1 }), r('b', { x: 3 })],
      ops: [{ op: 'update', key: 'b', values: { x: 3 } }],
    },
    {
      name: 'cleared cell',
      base: [r('a', { x: 1, y: 'k' })],
      local: [r('a', { x: 1 })],
      ops: [{ op: 'update', key: 'a', values: { y: null } }],
    },
    {
      name: 'append',
      base: [r('a')],
      local: [r('a'), r('n', { x: 1 })],
      ops: [{ op: 'insert', key: 'n', values: { x: 1 } }],
    },
    {
      name: 'insert in the middle',
      base: [r('a'), r('b')],
      local: [r('a'), r('n'), r('b')],
      ops: [{ op: 'insert', key: 'n', values: {}, before: 'b' }],
    },
    {
      name: 'remove',
      base: [r('a'), r('b')],
      local: [r('b')],
      ops: [{ op: 'remove', key: 'a' }],
    },
    {
      name: 'swap',
      base: [r('a', { x: 1 }), r('b'), r('c')],
      local: [r('b'), r('a', { x: 1 }), r('c')],
    },
    {
      name: 'reverse',
      base: [r('a'), r('b'), r('c'), r('d')],
      local: [r('d'), r('c'), r('b'), r('a')],
    },
    {
      name: 'mixed',
      base: [r('a', { x: 1 }), r('b'), r('c', { y: 2 }), r('d')],
      local: [r('n1'), r('c', { y: 3 }), r('a', { x: 1 }), r('n2'), r('d')],
    },
    { name: 'from empty', base: [], local: [r('a'), r('b')] },
    { name: 'to empty', base: [r('a'), r('b')], local: [] },
  ]
  for (const tc of cases) {
    it(tc.name, () => {
      const ops = diffRows(tc.base, tc.local)
      expect(ops).not.toBeNull()
      if (tc.ops) expect(ops).toEqual(tc.ops)
      expect(applyOps(tc.base, ops as RowOp[])).toEqual(tc.local)
    })
  }

  it('moves only rows that left their place', () => {
    const ops = diffRows([r('a'), r('b'), r('c'), r('d')], [r('a'), r('c'), r('d'), r('b')])
    expect(ops).toEqual([
      { op: 'remove', key: 'b' },
      { op: 'insert', key: 'b', values: {} },
    ])
  })

  it('reads null, undefined and an empty object as no rows', () => {
    expect(diffRows(null, [r('a')])).toEqual([{ op: 'insert', key: 'a', values: {} }])
    expect(diffRows(undefined, {})).toEqual([])
    expect(diffRows({}, null)).toEqual([])
  })

  it('gives null when a row cannot be named by key', () => {
    expect(diffRows([{ x: 1 }], [{ x: 2 }])).toBeNull()
    expect(diffRows([r('a')], [r('a'), { x: 1 }])).toBeNull()
    expect(diffRows([r('a'), r('a')], [r('a')])).toBeNull()
    expect(diffRows([r('a/b')], [r('a/b')])).toBeNull()
    expect(diffRows('text', [])).toBeNull()
  })

  it('applies to a value another user changed in other rows', () => {
    const base = [r('a', { x: 1 }), r('b', { x: 2 })]
    const ops = diffRows(base, [r('a', { x: 9 }), r('b', { x: 2 })]) as RowOp[]
    const theirs = [r('a', { x: 1 }), r('b', { x: 5 }), r('c', { x: 7 })]
    expect(applyOps(theirs, ops)).toEqual([r('a', { x: 9 }), r('b', { x: 5 }), r('c', { x: 7 })])
  })
})

describe('newRowKey', () => {
  it('makes valid, distinct keys', () => {
    const keys = new Set(Array.from({ length: 50 }, newRowKey))
    expect(keys.size).toBe(50)
    for (const k of keys) expect(rowKey({ key: k })).toBe(k)
  })
})

describe('diffRows cell comparison', () => {
  it('compares cells by value, not by reference', () => {
    const ops = diffRows([r('a', { tags: ['x'], n: 1 })], [r('a', { tags: ['x'], n: 2 })])
    expect(ops).toEqual([{ op: 'update', key: 'a', values: { n: 2 } }])
  })
})

describe('pruneRowOps', () => {
  it('drops ops on gone rows and appends inserts whose anchor is gone', () => {
    const ops: RowOp[] = [
      { op: 'remove', key: 'gone' },
      { op: 'update', key: 'gone', values: { x: 1 } },
      { op: 'update', key: 'a', values: { x: 2 } },
      { op: 'insert', key: 'n2', values: {}, before: 'gone' },
      { op: 'insert', key: 'n1', values: {}, before: 'n2' },
    ]
    const stored = [r('a'), r('c')]
    const pruned = pruneRowOps(ops, stored)
    expect(pruned).toEqual([
      { op: 'update', key: 'a', values: { x: 2 } },
      { op: 'insert', key: 'n2', values: {} },
      { op: 'insert', key: 'n1', values: {}, before: 'n2' },
    ])
    expect(applyOps(stored, pruned)).toEqual([r('a', { x: 2 }), r('c'), r('n1'), r('n2')])
  })
})
