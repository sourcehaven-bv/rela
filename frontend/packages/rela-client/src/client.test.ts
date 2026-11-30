import { describe, expect, it, vi } from 'vitest'
import { assertionHeader, cookieSession } from './auth'
import { createClient } from './client'
import {
  NotFoundError,
  PreconditionFailedError,
  ProvisioningError,
  RelaError,
  RelaNetworkError,
  SessionEndedError,
  UnauthorizedError,
  ValidationFailedError,
} from './errors'

type Call = { url: string; init: RequestInit }

function stub(...responses: (Response | (() => Response))[]) {
  const calls: Call[] = []
  const fn = vi.fn(async (url: URL | string, init?: RequestInit) => {
    calls.push({ url: String(url), init: init ?? {} })
    const r = responses.shift()
    if (!r) throw new Error('no more responses')
    return typeof r === 'function' ? r() : r
  })
  return { fetch: fn as unknown as typeof fetch, calls }
}

const json = (status: number, body: unknown, type = 'application/json') =>
  new Response(JSON.stringify(body), { status, headers: { 'content-type': type } })
const problem = (status: number, code: string) =>
  json(
    status,
    { type: `https://rela.dev/problems/${code}`, title: code, status, correlation_id: 'c1' },
    'application/problem+json'
  )

describe('request', () => {
  it('builds the URL under the project prefix', async () => {
    const s = stub(json(200, { ok: true }))
    const c = createClient({
      baseUrl: 'https://rela.example.com/p/acme/',
      auth: cookieSession(),
      fetch: s.fetch,
    })
    await c.get('/tickets', { query: { per_page: 5, fields: ['a', 'b'], q: undefined } })
    expect(s.calls[0].url).toBe(
      'https://rela.example.com/p/acme/api/v1/tickets?per_page=5&fields=a%2Cb'
    )
    expect(s.calls[0].init.credentials).toBe('same-origin')
    expect(s.calls[0].init.redirect).toBe('follow')
  })

  it('keeps a protocol-relative path on the origin', async () => {
    const s = stub(json(200, {}))
    const c = createClient({
      baseUrl: 'https://rela.example.com',
      auth: cookieSession(),
      fetch: s.fetch,
    })
    await c.get('//evil.example/x')
    expect(new URL(s.calls[0].url).origin).toBe('https://rela.example.com')
  })

  it('refuses a path that climbs out of the API base', async () => {
    const s = stub()
    const c = createClient({
      baseUrl: 'https://rela.example.com/p/acme',
      auth: cookieSession(),
      fetch: s.fetch,
    })
    await expect(c.get('/../../other/api/v1/x')).rejects.toThrow(/refusing/)
    expect(s.calls).toHaveLength(0)
  })

  it('fills and encodes path parameters, with or without the /api/v1 prefix', async () => {
    const s = stub(json(200, {}), json(200, {}))
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: s.fetch })
    await c.get('/api/v1/tasks/{id}', { params: { id: 'T 1/../x' } })
    await expect(c.get('/tasks/{id}')).rejects.toThrow(/missing path parameter id/)
    expect(s.calls[0].url).toBe('https://r.example/api/v1/tasks/T%201%2F..%2Fx')
  })

  it('rejects a non-http base', () => {
    expect(() => createClient({ baseUrl: 'file:///etc', auth: cookieSession() })).toThrow(TypeError)
  })

  it.each([
    [401, UnauthorizedError],
    [404, NotFoundError],
    [412, PreconditionFailedError],
    [422, ValidationFailedError],
    [500, RelaError],
  ] as const)('maps %i to its error class', async (status, Cls) => {
    const s = stub(problem(status, 'x'))
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: s.fetch })
    const err = await c.get('/t').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(Cls)
    expect((err as RelaError).correlationId).toBe('c1')
    expect((err as RelaError).code).toBe('x')
  })

  it('maps a non-JSON error body', async () => {
    const s = stub(new Response('boom', { status: 502 }))
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: s.fetch })
    await expect(c.get('/t')).rejects.toMatchObject({ status: 502, message: 'HTTP 502' })
  })

  it('treats an HTML page as an ended session', async () => {
    const s = stub(
      new Response('<html>sign in</html>', {
        status: 200,
        headers: { 'content-type': 'text/html' },
      })
    )
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: s.fetch })
    await expect(c.get('/t')).rejects.toBeInstanceOf(SessionEndedError)
  })

  it('treats a provisioning answer as an error', async () => {
    const s = stub(json(202, { status: 'provisioning' }), problem(503, 'tenant_provisioning'))
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: s.fetch })
    await expect(c.get('/t')).rejects.toBeInstanceOf(ProvisioningError)
    await expect(c.post('/t', { body: {} })).rejects.toBeInstanceOf(ProvisioningError)
  })

  it('wraps a network failure and an abort', async () => {
    const abort = Object.assign(new Error('x'), { name: 'AbortError' })
    const fetchFn = vi
      .fn()
      .mockRejectedValueOnce(new TypeError('down'))
      .mockRejectedValueOnce(abort)
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: fetchFn })
    await expect(c.get('/t')).rejects.toMatchObject({ name: 'RelaNetworkError', aborted: false })
    const err = await c.get('/t').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(RelaNetworkError)
    expect((err as RelaNetworkError).aborted).toBe(true)
  })

  it('sends JSON bodies', async () => {
    const s = stub(json(201, { id: 'T-1' }))
    const c = createClient({ baseUrl: 'https://r.example', auth: cookieSession(), fetch: s.fetch })
    await expect(c.post('/tickets', { body: { title: 'a' } })).resolves.toEqual({ id: 'T-1' })
    expect(s.calls[0].init.body).toBe('{"title":"a"}')
    expect((s.calls[0].init.headers as Record<string, string>)['Content-Type']).toBe(
      'application/json'
    )
  })
})

describe('assertionHeader', () => {
  it('sends the token, no cookies, no redirects', async () => {
    const s = stub(json(200, {}))
    const auth = assertionHeader({ getToken: async () => 'tok' })
    const c = createClient({ baseUrl: 'https://r.example', auth, fetch: s.fetch })
    await c.get('/_me')
    const h = s.calls[0].init.headers as Record<string, string>
    expect(h.Authorization).toBe('Bearer tok')
    expect(s.calls[0].init.credentials).toBe('omit')
    expect(s.calls[0].init.redirect).toBe('error')
  })

  it('uses a custom header without a scheme', async () => {
    const s = stub(json(200, {}))
    const auth = assertionHeader({ getToken: async () => 'tok', header: 'X-Auth-Assertion' })
    await createClient({ baseUrl: 'https://r.example', auth, fetch: s.fetch }).get('/t')
    expect((s.calls[0].init.headers as Record<string, string>)['X-Auth-Assertion']).toBe('tok')
  })

  it('refreshes once on 401 and retries once', async () => {
    const getToken = vi.fn(async ({ force }: { force: boolean }) => (force ? 'new' : 'old'))
    const s = stub(problem(401, 'unauthorized'), json(200, { ok: 1 }))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken }),
      fetch: s.fetch,
    })
    await expect(c.get('/t')).resolves.toEqual({ ok: 1 })
    expect((s.calls[1].init.headers as Record<string, string>).Authorization).toBe('Bearer new')
    expect(getToken).toHaveBeenCalledTimes(2)
  })

  it('gives up after one retry', async () => {
    const s = stub(problem(401, 'u'), problem(401, 'u'))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken: async () => 't' }),
      fetch: s.fetch,
    })
    await expect(c.get('/t')).rejects.toBeInstanceOf(UnauthorizedError)
    expect(s.calls).toHaveLength(2)
  })

  it('shares one forced refresh between concurrent 401s', async () => {
    let release!: () => void
    const gate = new Promise<void>((r) => (release = r))
    const getToken = vi.fn(async ({ force }: { force: boolean }) => {
      if (force) await gate
      return force ? 'new' : 'old'
    })
    const s = stub(problem(401, 'u'), problem(401, 'u'), json(200, 1), json(200, 2))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken }),
      fetch: s.fetch,
    })
    const both = Promise.all([c.get('/a'), c.get('/b')])
    await new Promise((r) => setTimeout(r, 0))
    release()
    await both
    expect(getToken.mock.calls.filter(([a]: [{ force: boolean }]) => a.force)).toHaveLength(1)
  })

  it('reports a failed token source as a failed retry', async () => {
    const getToken = vi.fn(async ({ force }: { force: boolean }) => {
      if (force) throw new Error('idp down')
      return 't'
    })
    const s = stub(problem(401, 'u'))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken }),
      fetch: s.fetch,
    })
    await expect(c.get('/t')).rejects.toBeInstanceOf(UnauthorizedError)
  })

  it('keeps the token out of errors', async () => {
    const s = stub(problem(403, 'forbidden'))
    const c = createClient({
      baseUrl: 'https://r.example',
      auth: assertionHeader({ getToken: async () => 'SECRET' }),
      fetch: s.fetch,
    })
    const err = await c.get('/t').catch((e: unknown) => e)
    expect(JSON.stringify(err)).not.toContain('SECRET')
    expect(JSON.stringify(Object.entries(err as object))).not.toContain('SECRET')
  })
})
