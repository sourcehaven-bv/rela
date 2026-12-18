import type { AuthProvider } from './auth'
import {
  RelaError,
  RelaNetworkError,
  SessionEndedError,
  ProvisioningError,
  errorFor,
} from './errors'

type Method = 'get' | 'post' | 'put' | 'patch' | 'delete'

type JsonOf<R> = R extends { content: { 'application/json': infer B } } ? B : unknown
type OkOf<Op> = Op extends { responses: infer Rs }
  ? 200 extends keyof Rs
    ? JsonOf<Rs[200]>
    : 201 extends keyof Rs
      ? JsonOf<Rs[201]>
      : unknown
  : unknown
type QueryOf<Op> = [Op] extends [never]
  ? Query
  : Op extends { parameters: { query?: infer Q } }
    ? Q
    : Record<string, unknown>
type BodyOf<Op> = [Op] extends [never]
  ? unknown
  : Op extends { requestBody?: { content: { 'application/json': infer B } } }
    ? B
    : unknown

/** The JSON body a 200 or 201 answer to `M path` carries, per generated types; `unknown` without them. */
export type ResponseOf<Paths, P, M extends Method> = [Paths] extends [never]
  ? unknown
  : P extends keyof Paths
    ? M extends keyof Paths[P]
      ? OkOf<Paths[P][M]>
      : unknown
    : unknown
type OpOf<Paths, P, M extends Method> = [Paths] extends [never]
  ? never
  : P extends keyof Paths
    ? M extends keyof Paths[P]
      ? Paths[P][M]
      : never
    : never

export type Query = Record<string, string | number | boolean | undefined | (string | number)[]>

export interface RequestOptions<Q = Query, B = unknown> {
  /** Values for `{name}` segments of a spec-style path; each is URL-encoded. */
  params?: Record<string, string>
  query?: Q
  body?: B
  headers?: Record<string, string>
  signal?: AbortSignal
}

export interface ClientOptions {
  /** The server origin plus any project prefix, e.g. `https://rela.example.com/p/acme`. */
  baseUrl: string
  auth: AuthProvider
  fetch?: typeof fetch
}

/** Builds `/api/v1` + path under the base; a path may already start with `/api/v1`, as spec keys do. */
function buildUrl(apiBase: URL, path: string, query?: Query, params?: Record<string, string>): URL {
  path = path.replace(/\{([^{}]+)\}/g, (_, name: string) => {
    const v = params?.[name]
    if (v === undefined) throw new TypeError(`missing path parameter ${name}`)
    if (v === '' || v === '.' || v === '..')
      throw new TypeError(`invalid path parameter ${name}: ${JSON.stringify(v)}`)
    return encodeURIComponent(v)
  })
  if (path === '/api/v1' || path.startsWith('/api/v1/')) path = path.slice('/api/v1'.length)
  const url = new URL(
    apiBase.pathname.replace(/\/$/, '') + (path.startsWith('/') ? path : '/' + path),
    apiBase
  )
  for (const [k, v] of Object.entries(query ?? {})) {
    if (v === undefined) continue
    url.searchParams.set(k, Array.isArray(v) ? v.join(',') : String(v))
  }
  return url
}

// URL normalizes IPv4 hosts, so only a dotted 127.x.x.x literal can match;
// a DNS name such as 127.example.com does not.
function isLoopback(host: string): boolean {
  return host === 'localhost' || host === '[::1]' || /^127(\.\d{1,3}){3}$/.test(host)
}

function isHtml(contentType: string, text: string): boolean {
  if (!contentType) return text.trimStart().startsWith('<')
  return /^(text\/html|application\/xhtml\+xml)\b/i.test(contentType)
}

function networkError(err: unknown, signal?: AbortSignal): RelaNetworkError {
  const aborted =
    signal?.aborted === true || (err as { name?: string } | null)?.name === 'AbortError'
  return new RelaNetworkError(aborted ? 'request aborted' : 'network error', aborted)
}

async function parseBody(
  res: Response,
  signal?: AbortSignal
): Promise<{ body: unknown; html: boolean }> {
  let text: string
  try {
    text = await res.text()
  } catch (err) {
    throw networkError(err, signal)
  }
  if (text === '') return { body: undefined, html: false }
  const contentType = res.headers.get('content-type') ?? ''
  if (isHtml(contentType, text)) return { body: undefined, html: true }
  try {
    return { body: JSON.parse(text), html: false }
  } catch {
    return { body: text, html: false }
  }
}

/**
 * A rela API client. `Paths` is the `paths` type generated from the project's
 * `/api/v1/_openapi.json` with `rela-client gen`; without it, bodies are `unknown`.
 */
export class RelaClient<Paths = never> {
  readonly apiBase: URL
  readonly auth: AuthProvider
  private readonly fetchFn: typeof fetch

  constructor(opts: ClientOptions) {
    const base = new URL(opts.baseUrl)
    if (base.protocol !== 'https:' && base.protocol !== 'http:') {
      throw new TypeError(`baseUrl must be http or https, got ${base.protocol}`)
    }
    if (opts.auth.carriesToken && base.protocol === 'http:' && !isLoopback(base.hostname)) {
      throw new TypeError('refusing to send a token over plain http to a non-loopback host')
    }
    base.pathname = base.pathname.replace(/\/?$/, '/') + 'api/v1'
    base.search = ''
    base.hash = ''
    this.apiBase = base
    this.auth = opts.auth
    this.fetchFn = opts.fetch ?? globalThis.fetch.bind(globalThis)
  }

  /**
   * Sends one request and returns the parsed JSON body.
   *
   * Throws a {@link RelaError} subclass for a failed status, an HTML answer
   * or a provisioning workspace, and {@link RelaNetworkError} when no
   * response arrived. A 401 is retried once after the auth provider refreshes.
   */
  async request<T = unknown>(method: string, path: string, opts: RequestOptions = {}): Promise<T> {
    const res = await this.raw(method, path, opts)
    const { body, html } = await parseBody(res, opts.signal)
    if (html && res.ok) throw new SessionEndedError('expected JSON, got an HTML page', res.status)
    if (
      res.status === 202 &&
      (body as { status?: unknown } | undefined)?.status === 'provisioning'
    ) {
      throw new ProvisioningError('workspace is being provisioned', 202)
    }
    if (!res.ok) throw errorFor(res.status, body)
    return body as T
  }

  /** Sends one request and returns the response unread; used for streams. */
  async raw(method: string, path: string, opts: RequestOptions = {}): Promise<Response> {
    const url = buildUrl(this.apiBase, path, opts.query as Query | undefined, opts.params)
    if (
      url.origin !== this.apiBase.origin ||
      !url.pathname.startsWith(this.apiBase.pathname + '/')
    ) {
      throw new TypeError(`refusing to send outside ${this.apiBase.href}`)
    }
    let authHeaders: Record<string, string> = {}
    const send = async (): Promise<Response> => {
      const headers: Record<string, string> = { Accept: 'application/json', ...opts.headers }
      if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
      authHeaders = await this.auth.prepare()
      Object.assign(headers, authHeaders)
      try {
        return await this.fetchFn(url, {
          method: method.toUpperCase(),
          headers,
          body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
          credentials: this.auth.credentials,
          redirect: this.auth.carriesToken ? 'error' : 'follow',
          signal: opts.signal,
        })
      } catch (err) {
        throw networkError(err, opts.signal)
      }
    }
    const res = await send()
    if (res.status !== 401 || !this.auth.onUnauthorized) return res
    if (!(await this.auth.onUnauthorized(authHeaders))) return res
    await res.body?.cancel().catch(() => undefined)
    return send()
  }

  get<P extends string>(
    path: P,
    opts?: RequestOptions<QueryOf<OpOf<Paths, P, 'get'>>>
  ): Promise<ResponseOf<Paths, P, 'get'>> {
    return this.request('GET', path, opts as RequestOptions)
  }

  post<P extends string>(
    path: P,
    opts?: RequestOptions<QueryOf<OpOf<Paths, P, 'post'>>, BodyOf<OpOf<Paths, P, 'post'>>>
  ): Promise<ResponseOf<Paths, P, 'post'>> {
    return this.request('POST', path, opts as RequestOptions)
  }

  put<P extends string>(
    path: P,
    opts?: RequestOptions<QueryOf<OpOf<Paths, P, 'put'>>, BodyOf<OpOf<Paths, P, 'put'>>>
  ): Promise<ResponseOf<Paths, P, 'put'>> {
    return this.request('PUT', path, opts as RequestOptions)
  }

  patch<P extends string>(
    path: P,
    opts?: RequestOptions<QueryOf<OpOf<Paths, P, 'patch'>>, BodyOf<OpOf<Paths, P, 'patch'>>>
  ): Promise<ResponseOf<Paths, P, 'patch'>> {
    return this.request('PATCH', path, opts as RequestOptions)
  }

  delete<P extends string>(
    path: P,
    opts?: RequestOptions<QueryOf<OpOf<Paths, P, 'delete'>>>
  ): Promise<ResponseOf<Paths, P, 'delete'>> {
    return this.request('DELETE', path, opts as RequestOptions)
  }
}

export { RelaError }

/** Creates a client; see {@link ClientOptions}. */
export function createClient<Paths = never>(opts: ClientOptions): RelaClient<Paths> {
  return new RelaClient<Paths>(opts)
}
