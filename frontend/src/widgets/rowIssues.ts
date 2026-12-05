import { ROW_KEY } from '@/composables/rowOps'

// RowIssue is one validation finding at a row of a `rows` value: `row` is
// 0-based, `field` names the cell when the finding is about one.
export interface RowIssue {
  row: number
  field?: string
  message: string
  severity: 'error' | 'warning'
}

export interface RowPointer {
  property: string
  row: number
  field?: string
}

const unescape = (token: string) => token.replace(/~1/g, '/').replace(/~0/g, '~')

/**
 * Parses a JSON pointer into a finding inside a rows value:
 * `/properties/<p>/<index>[/<field>]`, with a 0-based index. Any other
 * pointer gives null.
 */
export function parseRowPointer(pointer: string | undefined): RowPointer | null {
  const m = pointer?.match(/^\/properties\/([^/]+)\/(\d+)(?:\/([^/]+))?$/)
  if (!m) return null
  const out: RowPointer = { property: unescape(m[1]), row: Number(m[2]) }
  if (m[3] !== undefined) out.field = unescape(m[3])
  return out
}

/** The property a `/properties/<p>[/...]` pointer names, or undefined. */
export function propertyOfPointer(pointer: string | undefined): string | undefined {
  const m = pointer?.match(/^\/properties\/([^/]+)/)
  return m ? unescape(m[1]) : undefined
}

/** Groups findings with a row pointer by property. Others are skipped. */
export function rowIssuesByProperty(
  findings: { pointer?: string; message: string; severity: RowIssue['severity'] }[]
): Record<string, RowIssue[]> {
  const out: Record<string, RowIssue[]> = {}
  for (const f of findings) {
    const p = parseRowPointer(f.pointer)
    if (!p) continue
    ;(out[p.property] ??= []).push({
      row: p.row,
      field: p.field,
      message: f.message,
      severity: f.severity,
    })
  }
  return out
}

export interface RowsShapeProblem {
  kind: 'notList' | 'notObject' | 'tooMany' | 'unknownField' | 'nestedCell'
  row?: number
  field?: string
}

const isObject = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v)

/**
 * The first way a stored rows value breaks its declaration, mirroring the
 * server's shape check, or null when it fits. A string `key` cell is the
 * row's stable key, not a field. `row` is 1-based. Null,
 * undefined and an empty object (a cleared Lua table) count as an empty list.
 */
export function rowsShapeProblem(
  value: unknown,
  fields: Record<string, unknown>,
  max: number
): RowsShapeProblem | null {
  if (value === null || value === undefined) return null
  if (isObject(value) && Object.keys(value).length === 0) return null
  if (!Array.isArray(value)) return { kind: 'notList' }
  if (value.length > max) return { kind: 'tooMany' }
  for (const [i, row] of value.entries()) {
    if (!isObject(row)) return { kind: 'notObject', row: i + 1 }
    for (const [name, cell] of Object.entries(row)) {
      if (name === ROW_KEY && typeof cell === 'string') continue
      if (!Object.prototype.hasOwnProperty.call(fields, name))
        return { kind: 'unknownField', row: i + 1, field: name }
      if (typeof cell === 'object' && cell !== null)
        return { kind: 'nestedCell', row: i + 1, field: name }
    }
  }
  return null
}
