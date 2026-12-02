import { Marked, type Token, type Tokens } from 'marked'

/**
 * A rendered, structure-aware diff of two markdown documents.
 *
 * Both sides are split into units: top-level blocks, but every list item and
 * table row is a unit of its own. Units are matched by their source; removed
 * and added units are paired by word similarity, and a pair is diffed word by
 * word on its rendered HTML, so links, code and formatting never block it.
 *
 * The HTML is safe to inject: raw HTML in the markdown is escaped, link and
 * image URLs are limited to http(s), mailto and relative targets, and the diff
 * only reorders tags the renderer produced.
 */

export type BlockOp = 'equal' | 'add' | 'del' | 'change'

export interface DiffBlock {
  op: BlockOp
  html: string
}

export type DiffSegment =
  { kind: 'block'; block: DiffBlock } | { kind: 'collapsed'; blocks: DiffBlock[] }

const SAFE_URL = /^(?:https?:|mailto:|\/|#|\.{0,2}\/|[^:]*$)/i

function escapeHtml(s: string): string {
  return s
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
}

const marked = new Marked({
  gfm: true,
  renderer: {
    html: ({ text }: Tokens.HTML | Tokens.Tag) => escapeHtml(text),
    link({ href, title, tokens }: Tokens.Link) {
      const text = this.parser.parseInline(tokens)
      if (!SAFE_URL.test(href)) return text
      const t = title ? ` title="${escapeHtml(title)}"` : ''
      return `<a href="${escapeHtml(href)}"${t} rel="noopener noreferrer">${text}</a>`
    },
    image({ href, text }: Tokens.Image) {
      if (!SAFE_URL.test(href)) return escapeHtml(text)
      return `<img src="${escapeHtml(href)}" alt="${escapeHtml(text)}">`
    },
  },
})

type EditOp = { op: 'equal' | 'del' | 'add'; i: number; j: number }

/** Above this many DP cells the quadratic LCS is skipped (a UI freeze guard). */
const MAX_LCS_CELLS = 2_000_000

/**
 * Edit script between two arrays of keys. The common prefix and suffix are
 * trimmed first; if what is left is too large for the quadratic table, the
 * middle is reported as one removal followed by one addition.
 */
function lcsOps(a: string[], b: string[]): EditOp[] {
  let lo = 0
  while (lo < a.length && lo < b.length && a[lo] === b[lo]) lo++
  let hiA = a.length
  let hiB = b.length
  while (hiA > lo && hiB > lo && a[hiA - 1] === b[hiB - 1]) {
    hiA--
    hiB--
  }
  const out: EditOp[] = []
  for (let k = 0; k < lo; k++) out.push({ op: 'equal', i: k, j: k })
  const n = hiA - lo
  const m = hiB - lo
  if (n * m > MAX_LCS_CELLS) {
    for (let i = lo; i < hiA; i++) out.push({ op: 'del', i, j: lo })
    for (let j = lo; j < hiB; j++) out.push({ op: 'add', i: hiA, j })
  } else {
    const w = m + 1
    const dp = new Int32Array((n + 1) * w)
    for (let i = n - 1; i >= 0; i--) {
      for (let j = m - 1; j >= 0; j--) {
        dp[i * w + j] =
          a[lo + i] === b[lo + j]
            ? dp[(i + 1) * w + j + 1] + 1
            : Math.max(dp[(i + 1) * w + j], dp[i * w + j + 1])
      }
    }
    let i = 0
    let j = 0
    while (i < n && j < m) {
      if (a[lo + i] === b[lo + j]) out.push({ op: 'equal', i: lo + i++, j: lo + j++ })
      else if (dp[(i + 1) * w + j] >= dp[i * w + j + 1])
        out.push({ op: 'del', i: lo + i++, j: lo + j })
      else out.push({ op: 'add', i: lo + i, j: lo + j++ })
    }
    while (i < n) out.push({ op: 'del', i: lo + i++, j: lo + j })
    while (j < m) out.push({ op: 'add', i: lo + i, j: lo + j++ })
  }
  for (let k = 0; k < a.length - hiA; k++) out.push({ op: 'equal', i: hiA + k, j: hiB + k })
  return out
}

/** One diffable piece of a document: a block, a list item or a table row. */
interface Unit {
  kind: 'block' | 'li' | 'head' | 'row'
  key: string
  text: string
  html: string
  type: string
  depth: number
  ordered: boolean
  number?: number
  words: Set<string>
  side: 'a' | 'b'
  /** Index of the top-level list or table the unit belongs to, on its own side. */
  container: number
}

function wordsOf(text: string): Set<string> {
  return new Set(
    text
      .toLowerCase()
      .split(/[^\p{L}\p{N}]+/u)
      .filter(Boolean)
  )
}

function alignAttr(a: string | null | undefined): string {
  return a ? ` align="${a}"` : ''
}

type Base = Pick<Unit, 'side' | 'container'>

function listUnits(list: Tokens.List, depth: number, base: Base, out: Unit[]): void {
  list.items.forEach((item, idx) => {
    const own = item.tokens.filter((t) => t.type !== 'list' && t.type !== 'space')
    const raw = own
      .map((t) => t.raw)
      .join('')
      .trim()
    out.push({
      kind: 'li',
      key: `li|${depth}|${list.ordered ? 'o' : 'u'}|${item.loose ? 'l' : 't'}|${raw}`,
      text: raw,
      words: wordsOf(raw),
      ...base,
      html: (marked.parser(own) as string).trim(),
      type: 'li',
      depth,
      ordered: list.ordered,
      number: list.ordered ? Number(list.start === '' ? 1 : list.start) + idx : undefined,
    })
    for (const t of item.tokens)
      if (t.type === 'list') listUnits(t as Tokens.List, depth + 1, base, out)
  })
}

function unitsOf(markdown: string, side: 'a' | 'b'): Unit[] {
  const out: Unit[] = []
  marked.lexer(markdown).forEach((t, container) => {
    const base: Base = { side, container }
    if (t.type === 'space') return
    if (t.type === 'list') listUnits(t as Tokens.List, 0, base, out)
    else if (t.type === 'table') {
      const tbl = t as Tokens.Table
      const head = tbl.header.map((h) => h.text)
      out.push({
        kind: 'head',
        key: `head|${tbl.align.join(',')}|${head.join('|')}`,
        text: head.join(' '),
        html: head
          .map((h, i) => `<th${alignAttr(tbl.align[i])}>${marked.parseInline(h) as string}</th>`)
          .join(''),
        type: 'head',
        depth: 0,
        ordered: false,
        words: wordsOf(head.join(' ')),
        ...base,
      })
      for (const r of tbl.rows) {
        const cells = r.map((c) => c.text)
        out.push({
          kind: 'row',
          key: `row|${tbl.align.join(',')}|${cells.join('|')}`,
          text: cells.join(' '),
          html: cells
            .map((c, i) => `<td${alignAttr(tbl.align[i])}>${marked.parseInline(c) as string}</td>`)
            .join(''),
          type: 'row',
          depth: 0,
          ordered: false,
          words: wordsOf(cells.join(' ')),
          ...base,
        })
      }
    } else {
      out.push({
        kind: 'block',
        key: `b|${t.raw.trim()}`,
        text: t.raw,
        html: marked.parser([t as Token]) as string,
        type: t.type,
        depth: 0,
        ordered: false,
        words: wordsOf(t.raw),
        ...base,
      })
    }
  })
  return out
}

/** Jaccard similarity of two units' words; units with little in common are a removal plus an addition. */
function similarity(x: Set<string>, y: Set<string>): number {
  let shared = 0
  for (const w of x) if (y.has(w)) shared++
  const union = x.size + y.size - shared
  return union === 0 ? 1 : shared / union
}

/** A block holding list items or table rows, where removed words could land outside a cell or item. */
const NESTED_STRUCTURE = /<(?:li|tr)[\s>]/

const MIN_SIMILARITY = 0.3
/** Above this many candidate pairs, runs are paired by position instead of by best similarity. */
const MAX_ALIGN_CELLS = 40_000

/** Order-preserving pairing of removed and added units that maximises total similarity. */
function align(dels: Unit[], adds: Unit[]): [number, number][] {
  const n = dels.length
  const m = adds.length
  const score = (i: number, j: number) => {
    if (dels[i].type !== adds[j].type) return 0
    if (NESTED_STRUCTURE.test(dels[i].html) || NESTED_STRUCTURE.test(adds[j].html)) return 0
    const s = similarity(dels[i].words, adds[j].words)
    return s >= MIN_SIMILARITY ? s : 0
  }
  if (n * m > MAX_ALIGN_CELLS) {
    const pairs: [number, number][] = []
    for (let p = 0; p < Math.min(n, m); p++) if (score(p, p) > 0) pairs.push([p, p])
    return pairs
  }
  const s = Array.from({ length: n }, (_, i) => Array.from({ length: m }, (_, j) => score(i, j)))
  const dp = Array.from({ length: n + 1 }, () => new Float64Array(m + 1))
  for (let i = n - 1; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      const take = s[i][j] > 0 ? s[i][j] + dp[i + 1][j + 1] : 0
      dp[i][j] = Math.max(dp[i + 1][j], dp[i][j + 1], take)
    }
  }
  const pairs: [number, number][] = []
  let i = 0
  let j = 0
  while (i < n && j < m) {
    if (s[i][j] > 0 && dp[i][j] === s[i][j] + dp[i + 1][j + 1]) pairs.push([i++, j++])
    else if (dp[i][j] === dp[i + 1][j]) i++
    else j++
  }
  return pairs
}

const VOID_TAG = /^<(?:img|input|br|hr)\b/i
const INS = '<ins class="rl-rd__ins">'
const DEL = '<del class="rl-rd__del">'
const FMT = '<span class="rl-rd__fmt">'

function htmlTokens(html: string): string[] {
  return html.match(/<[^>]+>|&[#\w]+;|\s+|[\p{L}\p{N}_]+|[^<\s]/gu) ?? []
}

/** The stack of open tags (by name) in front of every token, to spot text whose formatting changed. */
function tagPaths(tokens: string[]): string[] {
  const stack: string[] = []
  return tokens.map((t) => {
    const path = stack.join('>')
    if (t.startsWith('</')) stack.pop()
    else if (t.startsWith('<') && !VOID_TAG.test(t) && !t.endsWith('/>')) stack.push(t)
    return path
  })
}

/**
 * Word diff of two rendered HTML fragments. The result keeps the structure of
 * `after`: its tags are emitted as they are, removed words are wrapped in
 * `<del>`, added words in `<ins>`, and unchanged words whose enclosing tags
 * changed (bold, a link target) in a formatting marker.
 */
function diffHtml(before: string, after: string): string {
  const x = htmlTokens(before)
  const y = htmlTokens(after)
  const px = tagPaths(x)
  const py = tagPaths(y)
  const ops = lcsOps(x, y)
  let out = ''
  let open = ''
  const setOpen = (tag: string) => {
    if (open === tag) return
    if (open) out += open === FMT ? '</span>' : open === INS ? '</ins>' : '</del>'
    out += tag
    open = tag
  }
  ops.forEach((o, k) => {
    const v = o.op === 'add' ? y[o.j] : x[o.i]
    const isTag = v.startsWith('<')
    const isSpace = /^\s+$/.test(v)
    if (isTag) {
      setOpen('')
      if (VOID_TAG.test(v) && o.op !== 'equal')
        out += (o.op === 'add' ? INS : DEL) + v + (o.op === 'add' ? '</ins>' : '</del>')
      else if (o.op !== 'del') out += v
      return
    }
    if (o.op === 'equal') {
      const next = ops[k + 1]
      const nextTag = next ? (next.op === 'add' ? INS : next.op === 'del' ? DEL : '') : ''
      if (
        isSpace &&
        open &&
        (open === nextTag || (open === FMT && next?.op === 'equal' && px[next.i] !== py[next.j]))
      ) {
        out += v
        return
      }
      setOpen(!isSpace && px[o.i] !== py[o.j] ? FMT : '')
      out += v
      return
    }
    if (isSpace && !open) {
      if (o.op === 'add') out += v
      return
    }
    setOpen(o.op === 'add' ? INS : DEL)
    out += v
  })
  setOpen('')
  return out
}

const VISIBLE_CHANGE = /class="rl-rd__(?:ins|del|fmt)"/

interface Row {
  op: 'equal' | 'add' | 'del' | 'change'
  unit: Unit
  html: string
  moved?: 'from' | 'to'
}

function diffUnits(before: string, after: string): Row[] {
  const a = unitsOf(before, 'a')
  const b = unitsOf(after, 'b')
  const ops = lcsOps(
    a.map((u) => u.key),
    b.map((u) => u.key)
  )
  const rows: Row[] = []
  let k = 0
  while (k < ops.length) {
    if (ops[k].op === 'equal') {
      const unit = b[ops[k++].j]
      rows.push({ op: 'equal', unit, html: unit.html })
      continue
    }
    const dels: Unit[] = []
    const adds: Unit[] = []
    while (k < ops.length && ops[k].op !== 'equal') {
      if (ops[k].op === 'del') dels.push(a[ops[k].i])
      else adds.push(b[ops[k].j])
      k++
    }
    let di = 0
    let ai = 0
    const flush = (dEnd: number, aEnd: number) => {
      while (di < dEnd) rows.push({ op: 'del', unit: dels[di], html: dels[di++].html })
      while (ai < aEnd) rows.push({ op: 'add', unit: adds[ai], html: adds[ai++].html })
    }
    for (const [p, q] of align(dels, adds)) {
      flush(p, q)
      const html = diffHtml(dels[p].html, adds[q].html)
      const changed = VISIBLE_CHANGE.test(html) || dels[p].key !== adds[q].key
      rows.push({ op: changed ? 'change' : 'equal', unit: adds[q], html })
      di++
      ai++
    }
    flush(dels.length, adds.length)
  }
  const added = new Map<string, Row[]>()
  for (const r of rows)
    if (r.op === 'add') added.set(r.unit.key, [...(added.get(r.unit.key) ?? []), r])
  for (const r of rows) {
    const twin = r.op === 'del' ? added.get(r.unit.key)?.shift() : undefined
    if (twin) {
      r.moved = 'from'
      twin.moved = 'to'
    }
  }
  return rows
}

function attrs(r: Row): string {
  const moved = r.moved ? ` data-moved="${r.moved}"` : ''
  return r.op === 'equal' ? moved : ` data-op="${r.op}"${moved}`
}

/** Rebuilds nested lists around a run of list-item rows. */
function renderList(rows: Row[]): string {
  let out = ''
  const stack: boolean[] = []
  const close = () => {
    out += stack.pop() ? '</li></ol>' : '</li></ul>'
  }
  for (const r of rows) {
    const d = r.unit.depth
    while (stack.length > d + 1) close()
    if (stack.length === d + 1 && stack[d] !== r.unit.ordered) close()
    if (stack.length === d + 1) out += '</li>'
    while (stack.length < d + 1) {
      stack.push(r.unit.ordered)
      out += r.unit.ordered ? '<ol>' : '<ul>'
    }
    const value = r.unit.number === undefined ? '' : ` value="${r.unit.number}"`
    out += `<li${value}${attrs(r)}>${r.html}`
  }
  while (stack.length) close()
  return out
}

function renderTable(rows: Row[]): string {
  const heads = rows.filter((r) => r.unit.kind === 'head')
  const head = heads.find((r) => r.op !== 'del') ?? heads[0]
  const thead = head ? `<thead><tr${attrs(head)}>${head.html}</tr></thead>` : ''
  const body = rows.filter((r) => r.unit.kind === 'row').map((r) => `<tr${attrs(r)}>${r.html}</tr>`)
  return `<table>${thead}<tbody>${body.join('')}</tbody></table>`
}

const FAMILY: Record<Unit['kind'], string> = {
  block: 'block',
  li: 'list',
  head: 'table',
  row: 'table',
}

/** Takes the run of rows from `start` that render as one list or one table. */
function takeRun(rows: Row[], start: number): Row[] {
  const family = FAMILY[rows[start].unit.kind]
  const seen: Partial<Record<'a' | 'b', number>> = {}
  const run: Row[] = []
  for (let k = start; k < rows.length && FAMILY[rows[k].unit.kind] === family; k++) {
    const u = rows[k].unit
    const sides: ('a' | 'b')[] =
      rows[k].op === 'del' ? ['a'] : rows[k].op === 'add' ? ['b'] : [u.side]
    if (sides.some((sd) => seen[sd] !== undefined && seen[sd] !== u.container)) break
    for (const sd of sides) seen[sd] = u.container
    if (
      family === 'table' &&
      u.kind === 'head' &&
      run.some((r) => r.unit.kind === 'row' && r.unit.side === u.side)
    )
      break
    run.push(rows[k])
  }
  return run
}

function groupOp(rows: Row[]): BlockOp {
  if (rows.every((r) => r.op === 'equal')) return 'equal'
  if (rows.every((r) => r.op === 'add')) return 'add'
  if (rows.every((r) => r.op === 'del')) return 'del'
  return 'change'
}

/** Diffs two markdown documents into renderable blocks, in document order. */
export function diffBlocks(before: string, after: string): DiffBlock[] {
  const rows = diffUnits(before, after)
  const blocks: DiffBlock[] = []
  let k = 0
  while (k < rows.length) {
    const r = rows[k]
    if (r.unit.kind === 'block') {
      const moved = r.moved ? `<span class="rl-rd__moved" data-moved="${r.moved}"></span>` : ''
      blocks.push({ op: r.op, html: r.html + moved })
      k++
      continue
    }
    const run = takeRun(rows, k)
    k += run.length
    blocks.push({
      op: groupOp(run),
      html: r.unit.kind === 'li' ? renderList(run) : renderTable(run),
    })
  }
  return blocks
}

/** Whether the two documents differ in anything the diff would show. */
export function hasChanges(before: string, after: string): boolean {
  return diffBlocks(before, after).some((b) => b.op !== 'equal')
}

/**
 * Folds runs of unchanged blocks that are longer than `2 * context` into one
 * collapsed segment, keeping `context` blocks next to every change.
 */
export function collapseUnchanged(blocks: DiffBlock[], context = 1): DiffSegment[] {
  const keep = new Array<boolean>(blocks.length).fill(false)
  blocks.forEach((b, i) => {
    if (b.op === 'equal') return
    for (let d = -context; d <= context; d++) {
      if (i + d >= 0 && i + d < blocks.length) keep[i + d] = true
    }
  })
  const segments: DiffSegment[] = []
  let run: DiffBlock[] = []
  const flush = () => {
    if (run.length === 1) segments.push({ kind: 'block', block: run[0] })
    else if (run.length > 1) segments.push({ kind: 'collapsed', blocks: run })
    run = []
  }
  blocks.forEach((b, i) => {
    if (keep[i]) {
      flush()
      segments.push({ kind: 'block', block: b })
    } else run.push(b)
  })
  flush()
  return segments
}
