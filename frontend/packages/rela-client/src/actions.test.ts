import { describe, expect, it, vi } from 'vitest'
import { cookieSession } from './auth'
import { createClient } from './client'
import { actions } from './actions'

describe('actions', () => {
  it('reads verbs and runs offered actions', async () => {
    const fetchFn = vi.fn(
      async () =>
        new Response('{"message":"done"}', { headers: { 'content-type': 'application/json' } })
    )
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: cookieSession(),
      fetch: fetchFn as never,
    })
    const a = actions(c, {
      id: 'TKT-1',
      _actions: { update: true, delete: false, 'action:approve': true, 'action:off': false },
    })
    expect(a.can('update')).toBe(true)
    expect(a.can('rename')).toBe(true)
    expect(a.can('delete')).toBe(false)
    expect(a.offered.map((x) => x.id)).toEqual(['approve'])
    await expect(a.offered[0].run()).resolves.toEqual({ message: 'done' })
    const [url, init] = fetchFn.mock.calls[0] as unknown as [URL, RequestInit]
    expect(url.pathname).toBe('/api/v1/_action/approve')
    expect(init.body).toBe('{"entity_ids":["TKT-1"]}')
  })
  it('treats a missing map as all verbs allowed and nothing offered', () => {
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession() })
    const a = actions(c, undefined)
    expect(a.can('update')).toBe(true)
    expect(a.offered).toEqual([])
  })
})
