import { describe, expect, it } from 'vitest'
import { collapseUnchanged, diffBlocks, hasChanges, type DiffBlock } from './renderedDiff'

const ops = (blocks: DiffBlock[]) => blocks.map((b) => b.op)

describe('diffBlocks', () => {
  it('marks identical documents as all equal', () => {
    const md = '# Title\n\nOne.\n\nTwo.'
    expect(ops(diffBlocks(md, md))).toEqual(['equal', 'equal', 'equal'])
  })

  it('marks a new block as added and a dropped block as removed', () => {
    const blocks = diffBlocks('Keep.\n\nDrop.', 'Keep.\n\nNew.')
    // The two paragraphs share nothing, so this is not an in-place edit.
    expect(ops(blocks)).toEqual(['equal', 'del', 'add'])
    expect(diffBlocks('Keep.', 'Keep.\n\nExtra.').map((b) => b.op)).toEqual(['equal', 'add'])
    expect(diffBlocks('Keep.\n\nGone.', 'Keep.').map((b) => b.op)).toEqual(['equal', 'del'])
  })

  it('highlights only the changed words inside a paragraph', () => {
    const [block] = diffBlocks('The quick brown fox', 'The quick red fox')
    expect(block.op).toBe('change')
    expect(block.html).toContain('<ins class="rl-rd__ins">red</ins>')
    expect(block.html).toContain('<del class="rl-rd__del">brown</del>')
    expect(block.html).toContain('The quick')
  })

  it('keeps list structure and diffs per item', () => {
    const [block] = diffBlocks('- a\n- b yearly\n- c', '- a\n- b monthly\n- c\n- d')
    expect(block.html.match(/<li[ >]/g)).toHaveLength(4)
    expect(block.html).toContain('<ins class="rl-rd__ins">monthly</ins>')
    expect(block.html).toContain('<del class="rl-rd__del">yearly</del>')
    expect(block.html).toContain('<li data-op="add">d</li>')
  })

  it('diffs table cells instead of replacing the table', () => {
    const before = '| L | T |\n| - | - |\n| High | 4 h |'
    const after = '| L | T |\n| - | - |\n| High | 2 h |'
    const blocks = diffBlocks(before, after)
    expect(ops(blocks)).toEqual(['change'])
    expect(blocks[0].html).toContain('<table>')
    expect(blocks[0].html).toContain('<ins class="rl-rd__ins">2</ins>')
  })

  it('shows blocks of different types as a removal and an addition', () => {
    expect(ops(diffBlocks('Some text', '```\ncode\n```'))).toEqual(['del', 'add'])
  })

  it('shows removed words as they were rendered', () => {
    const [block] = diffBlocks('Say **bold** now', 'Say plain now')
    expect(block.html).toContain('<del class="rl-rd__del">bold</del>')
    expect(block.html).not.toContain('<strong>')
  })

  it('escapes raw html', () => {
    const html = diffBlocks('Hi', 'Hi <img src=x onerror=alert(1)>')
      .map((b) => b.html)
      .join('')
    expect(html).not.toContain('<img')
    expect(html).toContain('&lt;img')
  })

  it('drops links with unsafe schemes but keeps safe ones', () => {
    const html = (md: string) =>
      diffBlocks('x', md)
        .map((b) => b.html)
        .join('')
    expect(html('[a](javascript:alert(1))')).not.toContain('<a')
    expect(html('[a](https://example.com)')).toContain('<a href="https://example.com"')
  })

  it('handles empty sides', () => {
    expect(diffBlocks('', '')).toEqual([])
    expect(ops(diffBlocks('', 'New.'))).toEqual(['add'])
    expect(ops(diffBlocks('Old.', ''))).toEqual(['del'])
  })
})

describe('diffBlocks safety and fallbacks', () => {
  const markerInAttribute = /="[^"]*&lt;(?:ins|del)/

  it('word-diffs a block with a link without touching its attributes', () => {
    const blocks = diffBlocks(
      'see [docs](http://x/a) two days',
      'see [docs](http://x/a) three days'
    )
    expect(ops(blocks)).toEqual(['change'])
    expect(blocks[0].html).toContain('<a href="http://x/a" rel="noopener noreferrer">docs</a>')
    expect(blocks[0].html).toContain('<ins class="rl-rd__ins">three</ins>')
    for (const b of blocks) expect(b.html).not.toMatch(markerInAttribute)
  })

  it('marks link text whose target changed', () => {
    const [block] = diffBlocks('see [docs](http://x/old) now', 'see [docs](http://x/new) now')
    expect(block.op).toBe('change')
    expect(block.html).toContain(
      '<a href="http://x/new" rel="noopener noreferrer"><span class="rl-rd__fmt">docs</span></a>'
    )
  })

  it('keeps markup typed as text escaped inside a change', () => {
    const html = diffBlocks('a b c', 'a <ins onclick=x> c')
      .map((b) => b.html)
      .join('')
    expect(html).not.toMatch(/<ins onclick/)
    expect(html).toContain('&lt;ins')
  })

  it('shows an added column inside one table', () => {
    const blocks = diffBlocks(
      '| A | B |\n| - | - |\n| 1 | 2 |',
      '| A | B | C |\n| - | - | - |\n| 1 | 2 | 3 |'
    )
    expect(ops(blocks)).toEqual(['change'])
    expect(blocks[0].html.match(/<table>/g)).toHaveLength(1)
    expect(blocks[0].html).toContain('<ins class="rl-rd__ins">3</ins>')
  })

  it('marks a heading whose level changed as reformatted', () => {
    const [block] = diffBlocks('# A', '## A')
    expect(block.op).toBe('change')
    expect(block.html).toContain('<h2><span class="rl-rd__fmt">A</span></h2>')
  })

  it('highlights words added to a heading', () => {
    const [block] = diffBlocks('## Access control', '## Access and identity control')
    expect(block.html).toContain(
      '<h2>Access <ins class="rl-rd__ins">and identity </ins>control</h2>'
    )
  })

  it('does not word-diff blocks that share little', () => {
    expect(ops(diffBlocks('Alpha beta gamma delta', 'Completely unrelated words here'))).toEqual([
      'del',
      'add',
    ])
  })

  it('stays fast on a very large one-line paragraph', () => {
    const words = (n: number, tag: string) =>
      Array.from({ length: n }, (_, i) => `${tag}${i % 7}w${i}`).join(' ')
    const start = performance.now()
    diffBlocks(words(10_000, 'a'), words(10_000, 'b'))
    expect(performance.now() - start).toBeLessThan(2000)
  })

  it('stays fast on a long whitespace run', () => {
    const start = performance.now()
    diffBlocks(`x${' '.repeat(60_000)}y z`, `q${' '.repeat(60_000)}y w`)
    expect(performance.now() - start).toBeLessThan(2000)
  })
})

describe('diffBlocks structure', () => {
  const steps = (n: number, skip?: number) =>
    Array.from({ length: n }, (_, i) => i)
      .filter((i) => i !== skip)
      .map((i, k) => `${k + 1}. Step number ${i} of the plan`)
      .join('\n')

  it('shows an item inserted in a numbered list as one addition', () => {
    const before = steps(6)
    const lines = before.split('\n')
    lines.splice(2, 0, '3. A brand new step')
    const after = lines.map((l, i) => l.replace(/^\d+\./, `${i + 1}.`)).join('\n')
    const [block] = diffBlocks(before, after)
    expect(block.html.match(/data-op=/g)).toHaveLength(1)
    expect(block.html).toContain('<li value="3" data-op="add">A brand new step</li>')
  })

  it('shows a removed item and an edited item separately', () => {
    const [block] = diffBlocks(steps(5), steps(5, 3).replace('number 1 of', 'number 1 in'))
    expect(block.html).toContain('<li value="4" data-op="del">Step number 3 of the plan</li>')
    expect(block.html).toContain('<del class="rl-rd__del">of</del><ins class="rl-rd__ins">in</ins>')
    expect(block.html.match(/data-op=/g)).toHaveLength(2)
  })

  it('word-diffs list items that contain links and code', () => {
    const before = '- See [a](/e/a) here\n- Keep `x` for 90 days\n- Last'
    const [block] = diffBlocks(before, before.replace('90', '180'))
    expect(block.html.match(/data-op=/g)).toHaveLength(1)
    expect(block.html).toContain(
      '<del class="rl-rd__del">90</del><ins class="rl-rd__ins">180</ins>'
    )
  })

  it('labels a moved item at both ends', () => {
    const [block] = diffBlocks(
      '- a one\n- b two\n- c three\n- d four',
      '- a one\n- c three\n- d four\n- b two'
    )
    expect(block.html).toContain('data-op="del" data-moved="from"')
    expect(block.html).toContain('data-op="add" data-moved="to"')
  })

  it('shows a ticked checkbox as a change of the box only', () => {
    const [block] = diffBlocks('- [ ] write it\n- [ ] ship it', '- [x] write it\n- [ ] ship it')
    expect(block.html).toContain(
      '<ins class="rl-rd__ins"><input checked="" disabled="" type="checkbox"></ins> write it'
    )
  })

  it('keeps nested lists nested', () => {
    const [block] = diffBlocks('- a\n  - b old\n- c', '- a\n  - b new\n- c')
    expect(block.html).toMatch(
      /^<ul><li>a<ul><li data-op="change">b .*<\/li><\/ul><\/li><li>c<\/li><\/ul>$/
    )
  })

  it('pairs an edited paragraph with its old version when a paragraph is inserted before it', () => {
    const blocks = diffBlocks(
      'Intro.\n\nWe meet on Monday to review risks.',
      'Intro.\n\n**Note:** rewritten.\n\nWe meet on Tuesday to review risks.'
    )
    expect(ops(blocks)).toEqual(['equal', 'add', 'change'])
  })

  it('shows an added table row as one addition', () => {
    const t = (rows: string) => `| L | T |\n| - | - |\n${rows}`
    const [block] = diffBlocks(
      t('| High | 4 h |\n| Low | 3 d |'),
      t('| High | 4 h |\n| Mid | 1 d |\n| Low | 3 d |')
    )
    expect(block.html.match(/data-op=/g)).toHaveLength(1)
    expect(block.html).toContain('<tr data-op="add">')
  })

  it('keeps punctuation and entities out of a changed word', () => {
    const [block] = diffBlocks(
      'Report to the officer. A & B',
      'Report to the officer within a day. A & B'
    )
    expect(block.html).toContain('officer <ins class="rl-rd__ins">within a day</ins>.')
    expect(block.html).toContain('A &amp; B')
  })

  it('marks a word that became bold', () => {
    const [block] = diffBlocks('All must sign.', 'All **must** sign.')
    expect(block.html).toContain('<strong><span class="rl-rd__fmt">must</span></strong>')
  })
})

describe('diffBlocks structural edits', () => {
  it.each([
    ['list type', '- a\n- b', '1. a\n2. b'],
    ['indent', '- a\n- b', '- a\n  - b'],
    ['loose list', '- a\n- b', '- a\n\n- b'],
    ['table alignment', '| h |\n| - |\n| x |', '| h |\n| :-: |\n| x |'],
  ])('reports a %s change', (_, before, after) => {
    expect(hasChanges(before, after)).toBe(true)
  })

  it('ignores renumbering alone', () => {
    expect(hasChanges('3. a\n4. b', '5. a\n6. b')).toBe(false)
  })

  it('diffs a table header edit as one changed header row', () => {
    const t = (h: string) => `| ${h} | k |\n| - | - |\n| 1 | 2 |\n| 3 | 4 |`
    const blocks = diffBlocks(t('h'), t('H'))
    expect(ops(blocks)).toEqual(['change'])
    expect(blocks[0].html.match(/<table>/g)).toHaveLength(1)
    expect(blocks[0].html).toContain('<thead><tr data-op="change">')
    expect(blocks[0].html.match(/<tr>/g)).toHaveLength(2)
  })

  it('keeps two adjacent tables with the same header apart', () => {
    const t = '| h |\n| - |\n| 1 |'
    const html = diffBlocks(`${t}\n\n${t}`, `${t}\n\n${t.replace('1', '2')}`)
      .map((b) => b.html)
      .join('')
    expect(html.match(/<table>/g)).toHaveLength(2)
  })

  it('replaces a blockquote holding a list instead of word-diffing it', () => {
    expect(ops(diffBlocks('> - a one\n> - b two', '> - a one\n> - b three'))).toEqual([
      'del',
      'add',
    ])
  })

  it('keeps two separate lists apart', () => {
    const html = diffBlocks('- a\n\ntext\n\n- b', '- a\n\n- b')
      .map((b) => b.html)
      .join('')
    expect(html.match(/<ul>/g)).toHaveLength(2)
  })

  it('does not double the space when a space is removed', () => {
    const [block] = diffBlocks('one two three four', 'one twothree four')
    expect(block.html).not.toContain('  ')
  })
})

describe('hasChanges', () => {
  it('is false for identical or whitespace-only differences between blocks', () => {
    expect(hasChanges('A\n\nB', 'A\n\n\n\nB')).toBe(false)
    expect(hasChanges('A', 'A')).toBe(false)
  })
  it('is true when text differs', () => {
    expect(hasChanges('A', 'B')).toBe(true)
  })
})

describe('collapseUnchanged', () => {
  const eq = (n: number): DiffBlock[] =>
    Array.from({ length: n }, (_, i) => ({ op: 'equal', html: `e${i}` }))
  const change: DiffBlock = { op: 'change', html: 'c' }

  it('folds long unchanged runs and keeps context next to a change', () => {
    const segs = collapseUnchanged([...eq(5), change, ...eq(5)], 1)
    expect(segs.map((s) => s.kind)).toEqual(['collapsed', 'block', 'block', 'block', 'collapsed'])
    const first = segs[0]
    expect(first.kind === 'collapsed' && first.blocks).toHaveLength(4)
  })

  it('does not fold a single unchanged block', () => {
    const segs = collapseUnchanged([...eq(2), change], 1)
    expect(segs.map((s) => s.kind)).toEqual(['block', 'block', 'block'])
  })

  it('keeps everything with enough context', () => {
    const segs = collapseUnchanged([...eq(2), change, ...eq(2)], 5)
    expect(segs.every((s) => s.kind === 'block')).toBe(true)
  })

  it('folds a fully unchanged document into one segment', () => {
    expect(collapseUnchanged(eq(4), 1).map((s) => s.kind)).toEqual(['collapsed'])
  })
})
