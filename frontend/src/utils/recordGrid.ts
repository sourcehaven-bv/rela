import type { RecordRow } from '@/api/records'

/** The Monday of the week `d` falls in, as a UTC date `YYYY-MM-DD`. */
export function weekStart(d: Date): string {
  const day = new Date(Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate()))
  day.setUTCDate(day.getUTCDate() - ((day.getUTCDay() + 6) % 7))
  return day.toISOString().slice(0, 10)
}

/** Today's calendar date where the user is, as a UTC midnight. */
export function localToday(now = new Date()): Date {
  return new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate()))
}

/** The date `n` days after `date`, both `YYYY-MM-DD`. */
export function addDays(date: string, n: number): string {
  const d = new Date(`${date}T00:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

/** The seven dates of the week that starts on `monday`. */
export function weekDays(monday: string): string[] {
  return Array.from({ length: 7 }, (_, i) => addDays(monday, i))
}

/** One cell: the rows behind it and the sum of their values. */
export interface GridCell {
  rows: RecordRow[]
  sum: number
}

/** The cell key of a row key and a date. */
export function cellKey(rowKey: string, date: string): string {
  return `${rowKey}\u0000${date}`
}

/**
 * Folds rows into cells by row key and UTC date. `rowKeyOf` returns the
 * row's key, or undefined to leave it out.
 */
export function foldCells(
  rows: RecordRow[],
  valueField: string,
  rowKeyOf: (r: RecordRow) => string | undefined
): Map<string, GridCell> {
  const out = new Map<string, GridCell>()
  for (const r of rows) {
    const rk = rowKeyOf(r)
    if (rk === undefined) continue
    const k = cellKey(rk, r.ts.slice(0, 10))
    const c = out.get(k) ?? { rows: [], sum: 0 }
    c.rows.push(r)
    c.sum += Number(r.fields[valueField] ?? 0)
    out.set(k, c)
  }
  return out
}

/** What saving a typed value into a cell does. */
export type CellEdit =
  | { op: 'none' }
  | { op: 'append'; value: string }
  | { op: 'update'; row: RecordRow; value: string }
  | { op: 'delete'; row: RecordRow }
  | { op: 'blocked'; reason: 'several' | 'invalid' }

/**
 * Plans the write for a typed value. Empty clears the cell. A cell with
 * more than one row cannot take a single value.
 */
export function planEdit(cell: GridCell | undefined, typed: string): CellEdit {
  const text = typed.trim().replace(',', '.')
  const rows = cell?.rows ?? []
  if (text !== '' && !/^-?\d+(\.\d+)?$/.test(text)) return { op: 'blocked', reason: 'invalid' }
  if (rows.length > 1) return { op: 'blocked', reason: 'several' }
  const [row] = rows
  if (text === '' || Number(text) === 0) return row ? { op: 'delete', row } : { op: 'none' }
  if (!row) return { op: 'append', value: text }
  if (Number(text) === (cell?.sum ?? 0)) return { op: 'none' }
  return { op: 'update', row, value: text }
}

/** Formats a sum for a cell; zero is empty. */
export function formatSum(n: number, scale = 2): string {
  if (n === 0) return ''
  return Number.isInteger(n) ? String(n) : n.toFixed(scale).replace(/0+$/, '').replace(/\.$/, '')
}

/** Splits pasted spreadsheet text into rows of cells. */
export function parsePaste(text: string): string[][] {
  return text
    .replace(/\r\n?/g, '\n')
    .replace(/\n$/, '')
    .split('\n')
    .map((line) => line.split('\t'))
}

/**
 * Runs the tasks of one key one after another, and tasks of different keys
 * side by side. A grid cell commits on Enter and again on the blur that
 * follows; run in parallel, both saves of a new cell would append.
 */
export function serialByKey(): (key: string, task: () => Promise<void>) => Promise<void> {
  const tails = new Map<string, Promise<void>>()
  return (key, task) => {
    const next = (tails.get(key) ?? Promise.resolve()).then(task, task)
    tails.set(key, next)
    const forget = () => {
      if (tails.get(key) === next) tails.delete(key)
    }
    next.then(forget, forget)
    return next
  }
}

/** Replaces the rows of `owner` on `date` with `fresh`. */
export function spliceDay(
  rows: RecordRow[],
  owner: string,
  date: string,
  fresh: RecordRow[]
): RecordRow[] {
  return [...rows.filter((r) => r.owner !== owner || r.ts.slice(0, 10) !== date), ...fresh]
}
