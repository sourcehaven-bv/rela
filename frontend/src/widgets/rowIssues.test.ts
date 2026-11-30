import { describe, it, expect } from 'vitest'
import { parseRowPointer, propertyOfPointer, rowIssuesByProperty } from './rowIssues'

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
