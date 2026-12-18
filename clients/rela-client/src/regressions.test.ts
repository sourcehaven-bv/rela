import { describe, expect, expectTypeOf, it, vi } from 'vitest'
import { assertionHeader, cookieSession } from './auth'
import { createClient } from './client'
import { actions } from './actions'
import { cursor } from './paging'
import { events } from './events'
import { RelaError, SessionEndedError } from './errors'

const json = (b: unknown, status = 200) =>
  new Response(JSON.stringify(b), { status, headers: { 'content-type': 'application/json' } })

describe('review regressions', () => {
  it('untyped client returns unknown', () => {
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: vi.fn(async () => json({})) as never,
    })
    expectTypeOf(c.get('/x')).resolves.toBeUnknown()
  })
  it('rejects dot path parameters', async () => {
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: vi.fn() as never,
    })
    await expect(c.get('/t/{id}', { params: { id: '..' } } as never)).rejects.toThrow()
  })
  it('treats a 502 HTML page as RelaError, not session end', async () => {
    const f = vi.fn(
      async () => new Response('<html>', { status: 502, headers: { 'content-type': 'text/html' } })
    )
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: f as never,
    })
    const err = await c.get('/x').catch((e) => e)
    expect(err).toBeInstanceOf(RelaError)
    expect(err).not.toBeInstanceOf(SessionEndedError)
  })
  it('refuses http with a token outside loopback', () => {
    const auth = assertionHeader({ getToken: async () => 't' })
    expect(() => createClient({ baseUrl: 'http://r.example', auth })).toThrow()
    expect(() => createClient({ baseUrl: 'http://127.example.com', auth })).toThrow()
    expect(() => createClient({ baseUrl: 'http://127.0.0.1:1', auth })).not.toThrow()
  })
  it('run rejects entity_id in input', async () => {
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: vi.fn() as never,
    })
    const a = actions(c, { id: 'T-1', _actions: { 'action:x': true } })
    await expect(a.offered[0].run({ entity_id: 'T-2' } as never)).rejects.toThrow()
  })
  it('stops when a cursor repeats', async () => {
    const f = vi.fn(async () => json({ entries: [{ id: 1 }], next_cursor: 'same' }))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: f as never,
    })
    const got = []
    for await (const x of cursor(c as never, '/_inbox')) got.push(x)
    expect(f.mock.calls.length).toBeLessThanOrEqual(2)
  })
  it('skips refresh when the token already changed', async () => {
    let n = 0
    const p = assertionHeader({ getToken: async () => `t${++n}` })
    await p.prepare()
    expect(await p.onUnauthorized!({ Authorization: 'old' })).toBe(true)
    expect(n).toBe(1)
  })
  it('reconnects after a mid-stream error and ends on a 4xx', async () => {
    const enc = new TextEncoder()
    let call = 0
    const f = vi.fn(async () => {
      call++
      if (call === 1)
        return new Response(
          new ReadableStream({
            start(ctl) {
              ctl.enqueue(enc.encode('id: 1\ndata: a\n\n'))
              setTimeout(() => ctl.error(new TypeError('terminated')), 0)
            },
          }),
          { headers: { 'content-type': 'text/event-stream' } }
        )
      if (call === 2)
        return new Response('id: 2\ndata: b\n\n', {
          headers: { 'content-type': 'text/event-stream' },
        })
      return json({ type: 'forbidden' }, 403)
    })
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: f as never,
    })
    const got: string[] = []
    await expect(
      (async () => {
        for await (const ev of events(c, { maxBackoffMs: 1 })) got.push(ev.data)
      })()
    ).rejects.toBeInstanceOf(RelaError)
    expect(got).toEqual(['a', 'b'])
  })
})
