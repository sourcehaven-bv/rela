/** Options passed to an assertion provider's token source. */
export interface TokenRequest {
  /** True after a 401: return a fresh token, not a cached one. */
  force: boolean
}

/**
 * How the client authenticates a request.
 *
 * `prepare` returns the headers to add. `onUnauthorized` is called once per
 * request after a 401, with the headers `prepare` gave it; returning true
 * retries the request one time.
 * `credentials` is the fetch credentials mode; `carriesToken` makes the
 * client refuse redirects and other origins.
 */
export interface AuthProvider {
  readonly credentials: RequestCredentials
  readonly carriesToken: boolean
  prepare(): Promise<Record<string, string>>
  onUnauthorized?(sent: Record<string, string>): Promise<boolean>
}

/**
 * Authenticates with the identity proxy's session cookie.
 *
 * For a browser page served from the same origin as rela. The client adds no
 * header and handles no token: the browser sends the cookie.
 */
export function cookieSession(): AuthProvider {
  return {
    credentials: 'same-origin',
    carriesToken: false,
    prepare: async () => ({}),
  }
}

export interface AssertionHeaderOptions {
  /** Returns the current token. Cache and refresh it yourself. */
  getToken(req: TokenRequest): Promise<string>
  /** The header rela reads (`--jwt-header`). Default `Authorization`. */
  header?: string
  /** A scheme prefix such as `Bearer`. Default `Bearer` for `Authorization`, none otherwise. */
  scheme?: string
}

/**
 * Sends a signed identity assertion (a JWT) in a header.
 *
 * Works with OIDC or any token source through `getToken`. A forced refresh
 * after a 401 is shared by all requests waiting on it. Cookies are never sent.
 */
export function assertionHeader(opts: AssertionHeaderOptions): AuthProvider {
  const header = opts.header ?? 'Authorization'
  const scheme = opts.scheme ?? (header.toLowerCase() === 'authorization' ? 'Bearer' : '')
  let token: Promise<string> | undefined
  let refreshing: Promise<boolean> | undefined

  const load = (force: boolean): Promise<string> => {
    if (force || !token) {
      token = opts.getToken({ force })
      token.catch(() => {
        token = undefined
      })
    }
    return token
  }

  return {
    credentials: 'omit',
    carriesToken: true,
    async prepare() {
      const value = await load(false)
      return { [header]: scheme ? `${scheme} ${value}` : value }
    },
    async onUnauthorized(sent) {
      const current = token && (await token.catch(() => undefined))
      if (current !== undefined && sent[header] !== (scheme ? `${scheme} ${current}` : current))
        return true
      refreshing ??= load(true)
        .then(
          () => true,
          () => false
        )
        .finally(() => {
          refreshing = undefined
        })
      return refreshing
    },
  }
}
