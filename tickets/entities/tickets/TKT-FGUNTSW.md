---
id: TKT-FGUNTSW
type: ticket
title: '@rela/client TypeScript SDK with pluggable auth'
kind: enhancement
priority: medium
effort: l
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Description

Ship `@rela/client`: a small hand-written TypeScript runtime plus per-project
types generated from `/api/v1/_openapi.json`. Auth is pluggable. Research:
RES-DGEH3TZ.

## Plan

1. **Package** `frontend/packages/rela-client` (npm workspace), ESM, zero runtime deps. Runs in browsers, Node 20+, Deno, Bun.
2. **Generator** `npx rela-client gen --url <server> --out rela.d.ts` wraps `openapi-typescript`; `--file` for an offline spec.
3. **`createClient<paths>({ baseUrl, auth, fetch? })`** returns typed `GET/POST/PATCH/DELETE` plus helpers.
4. **Auth** `interface AuthProvider { apply(req: Request): Promise<Request>; onUnauthorized?(res: Response): Promise<'retry' | 'fail'>; credentials: RequestCredentials }`.
   - `cookieSession()`: `credentials: 'same-origin'`, adds nothing; for the browser behind the identity proxy.
   - `assertionHeader({ getToken, header = 'Authorization', scheme = 'Bearer' })`: calls `getToken()` per request (user caches/refreshes), `credentials: 'omit'`; one retry on 401 after a single-flight `getToken({ force: true })`. Token requests use `redirect: 'error'` and only go to the `baseUrl` origin.
   - OIDC and others are user providers; documented with an oidc-client-ts example.
5. **Errors**: every non-2xx problem+json becomes `RelaError { status, type, code, title, detail, validationErrors, conflicts, correlationId }`, with subclasses `NotFoundError`, `ValidationFailedError` (422), `PreconditionFailedError` (412), `UnauthorizedError`, `ForbiddenError`; network/abort as `RelaNetworkError`; 202 `provisioning` as `ProvisioningError`; 2xx HTML as `SessionEndedError`. Logic ported from `frontend/src/api/errors.ts` without i18n.
6. **Paging**: `client.pages(path, params)` async iterator on `meta.has_more`/`meta.page`; `client.cursor(path, params)` on `next_cursor` (inbox, mentions).
7. **Realtime**: `client.events({ lastEventId, signal })` fetch-based SSE parser (headers work, unlike EventSource), auto-reconnect with backoff and `last_event_id` resume; `client.live.subscribe(conn, subs)`.
8. **Actions**: `client.actions(type, id)` reads `_actions`, returns `{ name, enabled, run(input) }`.
9. **Server change (prerequisite)**: admit no-cookie, no-origin requests on `/api/v1/_events`, `/_me`, `/_inbox` only when a verified JWT is present and the request has the existing `isCSRFExempt` shape (remote MCP precedent in `middleware_security.go`). Header-identity mode stays refused.
10. **SPA adoption** (follow-up): SPA reuses the package's error classifier and pager.
11. **Release**: publish from `release.yml` with npm provenance; version tracks server minor.
12. **Tests**: vitest unit tests; contract test generates types from the test server's spec and runs each helper against a real `rela-server` in JWT mode using `examples/jwt-proxy`.

## Location decision

Monorepo. The client's behaviour is set by server rules that change together
(CSRF exemption list, problem types, SSE framing). One PR can change both and
the contract test catches drift; an own repo cannot.

## Threat model: token handling

Assets: the bearer assertion (grants the user's full API access until `exp`),
the proxy session cookie.

| Threat | Mitigation in the design |
| --- | --- |
| Token in URLs (logs, Referer, history) | Never put a token in a query string. SSE uses fetch with headers, not EventSource. `last_event_id` is the only query value. |
| Token forwarded on redirect | Requests carrying a token use `redirect: 'error'`. Fetch strips only `Authorization` on cross-origin redirects, not `X-Auth-Assertion`. |
| Token sent to wrong host | Provider is bound to the client's `baseUrl` origin; `apply` refuses a request whose origin differs. |
| Token in errors or logs | `RelaError` holds status, problem body and correlation id; never the Request, headers or token. `toJSON` is explicit. |
| Token at rest | The package stores nothing. `getToken` belongs to the user; docs say in-memory in browsers, no localStorage. |
| Refresh storms and loops | Single-flight `getToken({force})`, at most one retry per request, then `UnauthorizedError`. |
| CSRF via the new `_events` exemption | Exemption needs a verified JWT AND the existing no-Cookie/no-Origin/no-Referer/no-Sec-Fetch shape. Browser cross-origin fetch with a custom header needs a CORS preflight rela never grants. Header-identity mode stays refused. |
| Client-set identity headers | Docs: a browser client never sets `X-Forwarded-User`; the proxy strips client assertion headers (as `examples/jwt-proxy` does). |
| Spoofed responses (HTML sign-in page) | A 2xx non-JSON response becomes `SessionEndedError`, never data. |
