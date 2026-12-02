# @sourcehaven-bv/rela-client

A small TypeScript client for the rela REST API. It has no runtime
dependencies and runs in browsers, Node 20+, Deno and Bun.

Each rela project has its own API, because the API follows the project's
schema. So the package has two parts:

- a hand-written runtime: auth, typed errors, paging, the event stream and
  the `_actions` map;
- types you generate per project from `/api/v1/_openapi.json`.

## Generate types

```bash
npm install @sourcehaven-bv/rela-client
npm install -D openapi-typescript
npx rela-client gen --url https://rela.example.com --out src/rela-api.d.ts
```

Use `--file openapi.json` for a spec on disk. When the server needs a token
to serve the spec, put the token in an environment variable and pass
`--header-env Authorization=RELA_TOKEN`, so the token never appears in the
command line. The variable must hold the whole header value, such as
`Bearer eyJ...`.

Generate the types again after a schema change.

## Create a client

```ts
import { createClient, cookieSession } from '@sourcehaven-bv/rela-client'
import type { paths } from './rela-api'

const rela = createClient<paths>({
  baseUrl: 'https://rela.example.com', // add /p/<id> for a prefixed project
  auth: cookieSession(),
})

const list = await rela.get('/api/v1/tasks', { query: { per_page: 20 } })
const task = await rela.get('/api/v1/tasks/{id}', { params: { id: 'TASK-1' } })
```

Paths may be written with or without `/api/v1`. The response types come
from the generated `paths`.

An array value in `query` is sent as one comma-joined parameter (`?status=a,b`), which is the form rela's list filters take.

## Auth

The client takes an `AuthProvider`. Two providers come with the package.

### Browser session cookie

`cookieSession()` is for a page served from the same origin as rela, behind
the identity proxy. The browser sends the proxy's session cookie. The client
adds no header and handles no token.

### Signed assertion header

`assertionHeader()` sends a JWT that rela verifies with `--jwt-issuer`,
`--jwt-audience` and `--jwt-jwks-url` (see the server security guide). Use
it for scripts, servers and single-page apps that hold a token:

```ts
import { assertionHeader, createClient } from '@sourcehaven-bv/rela-client'

const rela = createClient<paths>({
  baseUrl: 'https://rela.example.com',
  auth: assertionHeader({
    header: 'X-Auth-Assertion', // what --jwt-header names; default Authorization
    getToken: async ({ force }) => (force ? await tokens.refresh() : await tokens.current()),
  }),
})
```

`getToken` belongs to you. Cache the token and refresh it there. After a
401 the client calls `getToken({ force: true })` once, shared by every
request waiting on it, and retries each request one time.

### OIDC and your own providers

Any token source works through `getToken`. With oidc-client-ts:

```ts
import { UserManager } from 'oidc-client-ts'

const oidc = new UserManager({ authority, client_id, redirect_uri })
const auth = assertionHeader({
  getToken: async ({ force }) => {
    const user = force ? await oidc.signinSilent() : await oidc.getUser()
    if (!user) throw new Error('not signed in')
    return user.access_token
  },
})
```

The server checks the token's audience, so the token must be minted for
rela's `--jwt-audience`.

To write a provider from scratch, implement `AuthProvider`:

```ts
interface AuthProvider {
  readonly credentials: RequestCredentials // fetch credentials mode
  readonly carriesToken: boolean // true: refuse redirects and other origins
  prepare(): Promise<Record<string, string>> // headers to add
  onUnauthorized?(sent: Record<string, string>): Promise<boolean> // after a 401; true retries once
}
```

### How the client handles tokens

- A token never goes in a URL. The event stream uses `fetch` with headers,
  not `EventSource`.
- A request that carries a token refuses redirects. Fetch drops only
  `Authorization` on a cross-origin redirect, not a custom header.
- The client sends requests only under its own `baseUrl` and `/api/v1`.
- Errors hold the status, the problem body and the correlation id. They
  never hold headers or the token.
- The package stores nothing. In a browser, keep tokens in memory, not in
  `localStorage`.
- A browser must never set `X-Forwarded-User` or the assertion header
  itself when an identity proxy sets them. The proxy must strip both from
  incoming requests.

## Errors

Every failure is a typed error:

| Error                     | When                                                 |
| ------------------------- | ---------------------------------------------------- |
| `UnauthorizedError`       | 401 after the one retry                              |
| `ForbiddenError`          | 403                                                  |
| `NotFoundError`           | 404                                                  |
| `PreconditionFailedError` | 412, a write whose preconditions failed              |
| `ValidationFailedError`   | 422; see `validationErrors`                          |
| `ProvisioningError`       | the workspace is still being created                 |
| `SessionEndedError`       | an HTML page, usually the proxy's sign-in page       |
| `RelaError`               | any other failed status; the base class of all above |
| `RelaNetworkError`        | no response; `aborted` is true for an abort          |

`err.code` is the problem code, such as `not_found`. `err.problem` is the
whole problem document.

## Paging

```ts
import { cursor, pages } from '@sourcehaven-bv/rela-client'

for await (const task of pages(rela, '/tasks', { per_page: 100 })) {
  console.log(task)
}
for await (const entry of cursor(rela, '/_inbox')) {
  console.log(entry)
}
```

`pages` follows `meta.has_more` on entity lists. `cursor` follows
`next_cursor` on the inbox and mentions. Both stop on an empty page.

## Events

```ts
import { events } from '@sourcehaven-bv/rela-client'

const stop = new AbortController()
for await (const ev of events(rela, { signal: stop.signal })) {
  if (ev.event === 'entity:changed') console.log(JSON.parse(ev.data))
}
```

The stream reconnects after a drop. It waits up to 30 seconds between tries
and resumes from the last event id. A 401, 403 or 404 ends it with an error.
Use `subscribe(rela, conn, subscriptions)` to set live-view subscriptions.

## Actions

```ts
import { actions } from '@sourcehaven-bv/rela-client'

const task = await rela.get('/api/v1/tasks/{id}', { params: { id: 'TASK-1' } })
const a = actions(rela, task)
if (a.can('update')) {
  // show the edit control
}
for (const action of a.offered) await action.run()
```

`actions` reads the response's `_actions` map. `can(verb)` is true unless
the server sent `false`. `offered` lists the detail actions the server
offers; `run` acts on the response's `id`, or on the address you pass as
the third argument (`ID@face` on a type with faces). The map is a hint: the server checks
every call again.

## Script clients and the same-origin check

rela refuses API calls without an `Origin` header, unless the request is
provably not from a browser: no cookie, no `Origin`, no `Referer` and no
`Sec-Fetch-Site` header. A Node or Deno client sends none of these. The routes
open to such clients are listed in the server security guide, under
"Calling the API from curl, scripts, or non-browser clients".

## Versions and releases

The package version is the rela server version. Release tag `v26.12.0`
publishes `@sourcehaven-bv/rela-client@26.12.0`. Use the client version that
matches your server. The `version` in `package.json` is a placeholder; the
release workflow sets it from the tag.

Each stable release tag publishes the package from
`.github/workflows/release.yml`, with an npm provenance statement that links
the tarball to the workflow run and commit. Prerelease tags such as
`v26.12.0-alpha` are not published. In a project that depends on the
package, `npm audit signatures` verifies the registry signature and provenance
of every installed package, this one included:

```bash
npm audit signatures
```

## Development

```bash
npm test          # unit tests
npm run typecheck
npm run build
RELA_CONTRACT_URL=http://127.0.0.1:18765 npm run contract   # against a running rela-server
```
