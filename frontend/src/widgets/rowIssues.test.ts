import { describe, it, expect } from 'vitest'
import {
  parseRowPointer,
  propertyOfPointer,
  rowIssuesByProperty,
  rowsShapeProblem,
} from './rowIssues'

describe('parseRowPointer', () => {
  it.each([
    ['/properties/lines/0', { property: 'lines', row: 0 }],
    ['/properties/lines/2/qty', { property: 'lines', row: 2, field: 'qty' }],
    ['/properties/a~1b/1/c~0d', { property: 'a/b', row: 1, field: 'c~d' }],
    ['/properties/lines', null],
    ['/properties/lines/x/qty', null],
    ['/content', null],
    [undefined, null],
  ])('%s', (pointer, want) => {
    expect(parseRowPointer(pointer)).toEqual(want)
  })
})

describe('rowIssuesByProperty', () => {
  it('groups findings with a row pointer and skips the rest', () => {
    expect(
      rowIssuesByProperty([
        { pointer: '/properties/lines/1/qty', message: 'm', severity: 'error' },
        { pointer: '/properties/title', message: 'n', severity: 'error' },
      ])
    ).toEqual({ lines: [{ row: 1, field: 'qty', message: 'm', severity: 'error' }] })
  })

  it('names the property of any properties pointer', () => {
    expect(propertyOfPointer('/properties/lines/0')).toBe('lines')
    expect(propertyOfPointer('/relations/x')).toBeUndefined()
  })
})

describe('rowsShapeProblem', () => {
  const fields = { item: {}, qty: {} }
  it.each([
    ['null', null, null],
    ['undefined', undefined, null],
    ['an empty object', {}, null],
    ['a null cell', [{ item: null }], null],
    [
      'an inherited name',
      [{ constructor: 'x' }],
      { kind: 'unknownField', row: 1, field: 'constructor' },
    ],
    ['a valid list', [{ item: 'a', qty: 1 }, {}], null],
    ['a row key', [{ key: 'r1', item: 'a' }], null],
    ['a non-string key', [{ key: 1 }], { kind: 'unknownField', row: 1, field: 'key' }],
    ['a string', 'x', { kind: 'notList' }],
    ['an object', { item: 'a' }, { kind: 'notList' }],
    ['too many rows', [{}, {}, {}], { kind: 'tooMany' }],
    ['a null row', [{}, null], { kind: 'notObject', row: 2 }],
    ['an array row', [[]], { kind: 'notObject', row: 1 }],
    ['an unknown field', [{ shade: 'red' }], { kind: 'unknownField', row: 1, field: 'shade' }],
    ['an object cell', [{ qty: { a: 1 } }], { kind: 'nestedCell', row: 1, field: 'qty' }],
  ])('%s', (_, value, want) => {
    expect(rowsShapeProblem(value, fields, 2)).toEqual(want)
  })
})
