import { describe, expect, it, vi } from 'vitest'
import type { RecordRow } from '@/api/records'
import {
  cellKey,
  foldCells,
  formatSum,
  parsePaste,
  planEdit,
  serialByKey,
  spliceDay,
  weekDays,
  weekStart,
} from './recordGrid'

const row = (id: string, ts: string, hours: string, project = 'p'): RecordRow => ({
  id,
  type: 'hours',
  owner: 'O',
  ts,
  revision: 0,
  fields: { hours, project },
})

describe('weekStart', () => {
  it.each([
    ['2026-11-27T12:00:00Z', '2026-11-23'],
    ['2026-11-23T00:00:00Z', '2026-11-23'],
    ['2026-11-29T23:59:00Z', '2026-11-23'],
  ])('%s starts on %s', (d, want) => {
    expect(weekStart(new Date(d))).toBe(want)
  })
  it('spans seven days', () => {
    expect(weekDays('2026-12-28')).toEqual([
      '2026-12-28',
      '2026-12-29',
      '2026-12-30',
      '2026-12-31',
      '2027-01-01',
      '2027-01-02',
      '2027-01-03',
    ])
  })
})

describe('foldCells', () => {
  it('sums rows per row key and day', () => {
    const cells = foldCells(
      [
        row('1', '2026-11-23T00:00:00Z', '2'),
        row('2', '2026-11-23T00:00:00Z', '1.5'),
        row('3', '2026-11-24T00:00:00Z', '4', 'q'),
      ],
      'hours',
      (r) => String(r.fields.project)
    )
    expect(cells.get(cellKey('p', '2026-11-23'))?.sum).toBe(3.5)
    expect(cells.get(cellKey('p', '2026-11-23'))?.rows).toHaveLength(2)
    expect(cells.get(cellKey('q', '2026-11-24'))?.sum).toBe(4)
  })
})

describe('planEdit', () => {
  const one = { rows: [row('1', '2026-11-23T00:00:00Z', '2')], sum: 2 }
  const two = {
    rows: [row('1', '2026-11-23T00:00:00Z', '2'), row('2', '2026-11-23T00:00:00Z', '1')],
    sum: 3,
  }
  it.each([
    ['empty cell, value', undefined, '3', 'append'],
    ['empty cell, nothing', undefined, '', 'none'],
    ['one row, new value', one, '7,5', 'update'],
    ['one row, same value', one, '2', 'none'],
    ['one row, cleared', one, '', 'delete'],
    ['one row, zero', one, '0', 'delete'],
    ['several rows', two, '4', 'blocked'],
    ['not a number', undefined, 'abc', 'blocked'],
  ])('%s', (_, cell, typed, op) => {
    expect(planEdit(cell, typed).op).toBe(op)
  })
  it('normalises a decimal comma', () => {
    expect(planEdit(one, '7,5')).toMatchObject({ op: 'update', value: '7.5' })
  })
})

describe('formatSum and parsePaste', () => {
  it('formats', () => {
    expect([formatSum(0), formatSum(8), formatSum(1.5), formatSum(1 / 3)]).toEqual([
      '',
      '8',
      '1.5',
      '0.33',
    ])
  })
  it('parses tab-separated rows', () => {
    expect(parsePaste('1\t2\r\n3\t4\n')).toEqual([
      ['1', '2'],
      ['3', '4'],
    ])
  })
})

describe('serialByKey', () => {
  it('runs tasks of one key one after another, other keys alongside', async () => {
    const run = serialByKey()
    const log: string[] = []
    let release: () => void = () => {}
    const first = run('a', async () => {
      log.push('a1 start')
      await new Promise<void>((res) => (release = res))
      log.push('a1 end')
    })
    const second = run('a', async () => {
      log.push('a2')
    })
    const other = run('b', async () => {
      log.push('b')
    })
    await other
    expect(log).toEqual(['a1 start', 'b'])
    release()
    await Promise.all([first, second])
    expect(log).toEqual(['a1 start', 'b', 'a1 end', 'a2'])
  })

  it('runs the next task after a failed one', async () => {
    const run = serialByKey()
    const failed = run('a', () => Promise.reject(new Error('x')))
    const next = vi.fn(async () => {})
    await expect(failed).rejects.toThrow('x')
    await run('a', next)
    expect(next).toHaveBeenCalledOnce()
  })
})

describe('spliceDay', () => {
  it('replaces only the rows of that owner on that day', () => {
    const mine = row('1', '2026-11-23T00:00:00Z', '4')
    const otherDay = row('2', '2026-11-24T00:00:00Z', '3')
    const otherOwner = { ...row('3', '2026-11-23T00:00:00Z', '2'), owner: 'P' }
    const fresh = row('1', '2026-11-23T00:00:00Z', '5')
    expect(spliceDay([mine, otherDay, otherOwner], 'O', '2026-11-23', [fresh])).toEqual([
      otherDay,
      otherOwner,
      fresh,
    ])
  })
})
