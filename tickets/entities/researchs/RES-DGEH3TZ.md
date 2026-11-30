---
id: RES-DGEH3TZ
type: research
title: 'Design @sourcehaven-bv/rela-client: TypeScript SDK with pluggable auth'
summary: Thin fetch runtime with an AuthProvider interface; lives in frontend/packages/rela-client; Node realtime needs a server CSRF change
status: done
---

## Problem

Should rela ship a TypeScript SDK, `@sourcehaven-bv/rela-client`, and how? The user wants a
real SDK only if auth is pluggable. The no-package route (openapi-typescript
types plus plain fetch) is documented by a sibling session; this package builds
on it.

## Context

- **Types**: `/api/v1/_openapi.json` is per project (schema-driven). Types must be generated per project, so the package ships a runtime plus a generator wrapper over `openapi-typescript`, not baked types.
- **frontend/src/api/** (7.7k lines): built on axios and Vue-app state. `client.ts` imports i18n `t`, provisioning poll, read-only and access-refusal refs, as-of state. `errors.ts` imports i18n. `base.ts` reads a DOM meta tag. `live.ts` depends on `client`. Reusable without Vue: the `ProblemDetail`/`ValidationError` types and the `toApiError` classification logic (rewritten for fetch, no i18n), `channels.ts` path builders, the paging loop shape in `entities.ts` (listAll). Everything else is app wiring. Conclusion: extract by copy-and-trim into the package, then make the SPA consume the package's error and paging core in a later step. Do not move the SPA's client wholesale.
- **Paging**: entity lists use page paging (`meta.page`, `meta.has_more`), not cursors. Cursors exist only on inbox and mentions (`next_cursor`). The runtime needs both iterators.
- **Realtime**: `/api/v1/_events` is SSE with `last_event_id` resume; live-view subscriptions via `PUT /_events/{conn}/subscriptions`.
- **CSRF gate** (`internal/dataentry/middleware_security.go`, `isCSRFExempt`): a non-browser client (no Cookie, Origin, Referer, Sec-Fetch-*) is exempt only on `_schema`, `_openapi.json` and data routes `/api/v1/{plural}...` (which covers `/{plural}/{id}/_actions`). `/_events`, `/_inbox`, `/_me` refuse non-browser clients with 403 `origin_missing`. So a Node client cannot use realtime today. A server change is needed: extend the exemption to `_events` and the other surfaces a script client needs. (Shipped in every identity mode, like batch and records; see PLAN-UUX3P5U.)
- **Auth modes the server supports**: browser session cookie set by the fronting proxy (same-origin); verified ES256 assertion in `--jwt-header` (default `X-Auth-Assertion`, `Bearer` stripped); `--principal-header` (trusted proxy only, never from a client).

## Options

### A. No package (status quo + docs)
Users generate types and write their own fetch wrapper. Pros: zero maintenance. Cons: every
user rewrites problem+json, paging, SSE resume, auth refresh. Effort: done by
sibling session.

### B. Thin fetch runtime, pluggable `AuthProvider`
Runtime ~600 lines: `createClient<paths>({baseUrl, auth, fetch})`, `RelaError`
hierarchy from problem+json, `pages()`/`cursor()` async iterators, `events()`
SSE with resume (fetch-based, so headers work; native EventSource cannot set
headers), `actions(entity)` typed `_actions` invoke. `AuthProvider { apply(req):
Promise<Request>; onUnauthorized?(res): Promise<'retry'|'fail'> }`. Ships
`cookieSession()` (credentials: same-origin, no token handling) and
`assertionHeader({header, getToken})`. OIDC is user-supplied via `getToken`. CLI
`rela-client gen --url` wraps openapi-typescript. Pros: small, typed, auth stays
out of rela. Cons: needs the server CSRF change for
Node realtime. Effort: M.

### C. Full generated SDK (generated client classes)
Pros: no hand code. Cons: per-project regeneration of a large runtime, poor
problem+json and SSE, ugly API. Effort: M, high upkeep.

### Location
- **Monorepo `frontend/packages/rela-client`** (npm workspace already exists): versioned with the server, contract tests run against the real OpenAPI in CI, the SPA can adopt the core. Publish from release workflow.
- **Own repo**: independent release cadence, but drifts from server behaviour (CSRF rules, problem types) without a cross-repo contract test.

## Recommendation

Option B in the monorepo at `frontend/packages/rela-client`, published as
`@sourcehaven-bv/rela-client` from the release workflow, version-locked to the server's API
major. The wire contract (problem types, CSRF exemption, SSE format) changes
with the server, so it must be tested in the same PR. Precondition: a server
change to admit non-browser requests on `_events`, `_me`, `_inbox` and
`_action`. As shipped, this applies in every identity mode (see PLAN-UUX3P5U).
