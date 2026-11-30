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
