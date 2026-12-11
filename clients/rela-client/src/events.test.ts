import { describe, expect, it, vi } from 'vitest'
import { assertionHeader } from './auth'
import { createClient } from './client'
import { events, parseSSE, type RelaEvent } from './events'
import { RelaError } from './errors'

function streamOf(...chunks: string[]): ReadableStream<Uint8Array> {
  const enc = new TextEncoder()
  return new ReadableStream({
    start(ctl) {
      for (const c of chunks) ctl.enqueue(enc.encode(c))
      ctl.close()
    },
  })
}

async function all(it: AsyncIterable<RelaEvent>): Promise<RelaEvent[]> {
  const out: RelaEvent[] = []
  for await (const x of it) out.push(x)
  return out
}

describe('parseSSE', () => {
  it('parses split frames, multi-line data, comments and CRLF', async () => {
    const got = await all(
      parseSSE(
        streamOf(
          ': hi\n',
          'event: entity:changed\nid: 7\nda',
          'ta: {"a":1}\ndata: x\n\n',
          'data: plain\r\n\r\n'
        )
      )
    )
    expect(got).toEqual([
      { event: 'entity:changed', id: '7', data: '{"a":1}\nx' },
      { event: 'message', id: '7', data: 'plain' },
    ])
  })
})

describe('events', () => {
  it('resumes after a drop with last_event_id and the auth header', async () => {
    const ctl = new AbortController()
    const seen: { url: string; auth: string }[] = []
    const bodies = ['id: 1\nevent: ping\ndata: a\n\n', 'id: 2\nevent: ping\ndata: b\n\n']
    const fetchFn = vi.fn(async (url: URL, init: RequestInit) => {
      seen.push({ url: url.search, auth: (init.headers as Record<string, string>).Authorization })
      const body = bodies.shift()
      if (body === undefined) throw new TypeError('down')
      return new Response(streamOf(body), { headers: { 'content-type': 'text/event-stream' } })
    })
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken: async () => 't' }),
      fetch: fetchFn as never,
    })
    const got: string[] = []
    for await (const ev of events(c, { signal: ctl.signal, maxBackoffMs: 1 })) {
      got.push(ev.data)
      if (got.length === 2) ctl.abort()
    }
    expect(got).toEqual(['a', 'b'])
    expect(seen[0].url).toBe('')
    expect(seen[1].url).toBe('?last_event_id=1')
    expect(seen.every((s) => s.auth === 'Bearer t')).toBe(true)
    expect(seen.every((s) => !s.url.includes('t='))).toBe(true)
  })

  it('ends with an error on 403', async () => {
    const fetchFn = vi.fn(async () => new Response('{}', { status: 403 }))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken: async () => 't' }),
      fetch: fetchFn as never,
    })
    await expect(all(events(c))).rejects.toBeInstanceOf(RelaError)
  })
})
