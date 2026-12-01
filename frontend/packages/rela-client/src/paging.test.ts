import { describe, expect, it, vi } from 'vitest'
import { cookieSession } from './auth'
import { createClient } from './client'
import { cursor, pages } from './paging'

function client(bodies: unknown[]) {
  const urls: string[] = []
  const fetchFn = vi.fn(async (url: URL) => {
    urls.push(url.search)
    return new Response(JSON.stringify(bodies.shift()), {
      headers: { 'content-type': 'application/json' },
    })
  })
  return {
    c: createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: fetchFn as never,
    }),
    urls,
  }
}

async function all<T>(it: AsyncIterable<T>): Promise<T[]> {
  const out: T[] = []
  for await (const x of it) out.push(x)
  return out
}

describe('pages', () => {
  it('follows has_more', async () => {
    const { c, urls } = client([
      { data: [1, 2], meta: { page: 1, has_more: true } },
      { data: [3], meta: { page: 2, has_more: false } },
    ])
    expect(await all(pages(c, '/tickets', { per_page: 2 }))).toEqual([1, 2, 3])
    expect(urls).toEqual(['?per_page=2&page=1', '?per_page=2&page=2'])
  })

  it('stops on an empty page that claims more', async () => {
    const { c } = client([{ data: [], meta: { page: 1, has_more: true } }])
    expect(await all(pages(c, '/tickets'))).toEqual([])
  })
})

describe('cursor', () => {
  it('follows next_cursor over inbox entries', async () => {
    const { c, urls } = client([{ entries: ['a'], next_cursor: 'k1' }, { entries: ['b'] }])
    expect(await all(cursor(c, '/_inbox'))).toEqual(['a', 'b'])
    expect(urls).toEqual(['', '?cursor=k1'])
  })
})
