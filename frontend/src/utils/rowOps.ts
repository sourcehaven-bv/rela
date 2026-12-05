// Row operations for a `rows` property (TKT-JM663OU). Autosave sends a rows
// edit as the operations that turn the value the form loaded into the value
// the user made, keyed by each row's stable `key` cell (TKT-U0M2FS1). The
// server applies them to the value it stores, so two users who edit different
// rows both keep their change. A property whose rows cannot all be named by
// key is still sent whole. After a 422 invalid_row_op (a row someone else
// removed), autosave prunes the ops against the stored rows and retries once;
// if that fails too, it re-reads the entity and shows the stored rows.
//
// Accepted trade-offs: two edits to the same cell of one row keep the later
// one; a moved row is removed and inserted again with the mover's cells; a
// row appended at the end lands after rows others appended meanwhile.

import { deepEqual } from '@/utils/deepEqual'

export const ROW_KEY = 'key'

export interface RowOp {
  op: 'insert' | 'update' | 'remove'
  key?: string
  before?: string
  values?: Record<string, unknown>
}

type Row = Record<string, unknown>

const ROW_KEY_PATTERN = /^[A-Za-z0-9_-]{1,64}$/
const KEY_ALPHABET = 'abcdefghijklmnopqrstuvwxyz0123456789'
const NEW_KEY_LENGTH = 12
const UNBIASED_BYTE_LIMIT = 252

/** A fresh random row key, in the server's key alphabet. */
export function newRowKey(): string {
  let out = ''
  while (out.length < NEW_KEY_LENGTH) {
    for (const b of crypto.getRandomValues(new Uint8Array(NEW_KEY_LENGTH))) {
      if (b < UNBIASED_BYTE_LIMIT && out.length < NEW_KEY_LENGTH)
        out += KEY_ALPHABET[b % KEY_ALPHABET.length]
    }
  }
  return out
}

/** The key of a row, or undefined when it has no valid one. */
export function rowKey(row: unknown): string | undefined {
  if (typeof row !== 'object' || row === null || Array.isArray(row)) return undefined
  const k = (row as Row)[ROW_KEY]
  return typeof k === 'string' && ROW_KEY_PATTERN.test(k) ? k : undefined
}

function rowsOf(value: unknown): Row[] | null {
  if (value === null || value === undefined) return []
  if (Array.isArray(value)) return value as Row[]
  if (typeof value === 'object' && Object.keys(value).length === 0) return []
  return null
}

function keysOf(rows: Row[]): string[] | null {
  const keys = rows.map(rowKey)
  if (keys.some((k) => k === undefined)) return null
  return new Set(keys).size === keys.length ? (keys as string[]) : null
}

function cells(row: Row): Row {
  const { [ROW_KEY]: _key, ...rest } = row
  return rest
}

function cellChanges(base: Row, local: Row): Row | null {
  const out: Row = {}
  for (const [k, v] of Object.entries(cells(local))) {
    if (!deepEqual(base[k], v)) out[k] = v
  }
  for (const k of Object.keys(cells(base))) {
    if (!(k in local)) out[k] = null
  }
  return Object.keys(out).length ? out : null
}

/**
 * The positions in `seq` of its longest strictly increasing run: the kept
 * rows that stay in place. The rest moved.
 */
function longestIncreasing(seq: number[]): Set<number> {
  const tails: number[] = []
  const prev = new Array<number>(seq.length).fill(-1)
  for (let i = 0; i < seq.length; i++) {
    let lo = 0
    let hi = tails.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (seq[tails[mid]] < seq[i]) lo = mid + 1
      else hi = mid
    }
    if (lo > 0) prev[i] = tails[lo - 1]
    tails[lo] = i
  }
  const out = new Set<number>()
  for (let i = tails.length ? tails[tails.length - 1] : -1; i >= 0; i = prev[i]) out.add(i)
  return out
}

/**
 * The row operations that turn `base` into `local`, or null when they cannot
 * be expressed by key: a row of either side lacks a valid key, or a key
 * repeats. Removes come first, then cell updates, then inserts from the end
 * of `local` backwards, each placed before the row that follows it. A row
 * whose place changed is removed and inserted again with all its cells.
 * Values never name the key cell. An empty list means nothing changed.
 */
export function diffRows(base: unknown, local: unknown): RowOp[] | null {
  const baseRows = rowsOf(base)
  const localRows = rowsOf(local)
  if (!baseRows || !localRows) return null
  const baseKeys = keysOf(baseRows)
  const localKeys = keysOf(localRows)
  if (!baseKeys || !localKeys) return null

  const basePos = new Map(baseKeys.map((k, i) => [k, i]))
  const kept = localKeys.map((k, i) => ({ k, i })).filter(({ k }) => basePos.has(k))
  const inPlace = longestIncreasing(kept.map(({ k }) => basePos.get(k) as number))
  const stays = new Set(kept.filter((_, j) => inPlace.has(j)).map(({ k }) => k))

  const ops: RowOp[] = []
  for (const k of baseKeys) {
    if (!stays.has(k)) ops.push({ op: 'remove', key: k })
  }
  for (const [i, k] of localKeys.entries()) {
    if (!stays.has(k)) continue
    const values = cellChanges(baseRows[basePos.get(k) as number], localRows[i])
    if (values) ops.push({ op: 'update', key: k, values })
  }
  for (let i = localKeys.length - 1; i >= 0; i--) {
    const k = localKeys[i]
    if (stays.has(k)) continue
    const op: RowOp = { op: 'insert', key: k, values: cells(localRows[i]) }
    if (i + 1 < localKeys.length) op.before = localKeys[i + 1]
    ops.push(op)
  }
  return ops
}

/**
 * The ops that still apply to `stored`: an update or remove of a row that is
 * gone is dropped, and an insert whose `before` row is gone is appended. Used
 * once after a 422 invalid_row_op, so the user's other row edits still land.
 */
export function pruneRowOps(ops: RowOp[], stored: unknown): RowOp[] {
  const present = new Set((rowsOf(stored) ?? []).map(rowKey).filter((k) => k !== undefined))
  const out: RowOp[] = []
  for (const op of ops) {
    if (op.op === 'insert') {
      if (op.key) present.add(op.key)
      const { before, ...rest } = op
      out.push(before && !present.has(before) ? rest : op)
    } else if (op.key && present.has(op.key)) {
      out.push(op)
      if (op.op === 'remove') present.delete(op.key)
    }
  }
  return out
}
