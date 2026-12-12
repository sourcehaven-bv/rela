import { describe, expect, it } from 'vitest'
import { actions, createClient, cookieSession, events, NotFoundError, pages } from '../src'
import type { paths } from './rela-api'

declare const process: { env: Record<string, string | undefined> }

const url = process.env.RELA_CONTRACT_URL

describe.skipIf(!url)('contract against a live rela-server', () => {
  const c = createClient<paths>({ baseUrl: url ?? 'http://127.0.0.1', auth: cookieSession() })

  it('reads the schema and pages a list with generated types', async () => {
    const first = await c.get('/api/v1/areas', { query: { per_page: 1 } })
    expect(Array.isArray(first.data)).toBe(true)
    const rows: unknown[] = []
    for await (const row of pages(c, '/areas', { per_page: 1 })) rows.push(row)
    expect(rows.length).toBe(first.meta.total ?? rows.length)
  })

  it('maps a missing entity to NotFoundError', async () => {
    await expect(c.get('/api/v1/areas/{id}', { params: { id: 'NOPE-0' } })).rejects.toBeInstanceOf(
      NotFoundError
    )
  })

  it('reads _me and _actions as a script client', async () => {
    await expect(c.get('/api/v1/_me')).resolves.toBeTruthy()
    const list = await c.get('/api/v1/areas', { query: { per_page: 1 } })
    expect(actions(c, list).can('create')).toBe(true)
  })

  it('opens the event stream as a script client', async () => {
    const ctl = new AbortController()
    const first = await (async () => {
      for await (const ev of events(c, { signal: ctl.signal })) {
        ctl.abort()
        return ev
      }
    })()
    expect(first?.event).toBeTruthy()
  })
})
