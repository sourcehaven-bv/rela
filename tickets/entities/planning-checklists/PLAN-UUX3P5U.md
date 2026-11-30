---
id: PLAN-UUX3P5U
type: planning-checklist
title: 'Planning: @sourcehaven-bv/rela-client TypeScript SDK with pluggable auth'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: package `frontend/packages/rela-client` (runtime, two auth
providers, typed errors, page and cursor iterators, fetch-based SSE, `_actions`
helper, `rela-client gen` wrapper); server CSRF exemption for `_events`, `_me`,
`_inbox` script clients; README. Out: npm publish workflow, SPA adoption of the
package, OIDC provider (user-supplied).

**Acceptance Criteria:**
1. A request with `assertionHeader` carries the header, `redirect: 'error'`, no cookie; a 401 triggers one forced refresh shared by concurrent requests, then `UnauthorizedError`. (unit)
2. A token request to another origin is refused before sending. (unit)
3. problem+json 404/412/422/401/403 map to their classes; HTML 2xx → `SessionEndedError`; 202 provisioning → `ProvisioningError`; errors hold no headers. (unit)
4. `pages()` follows `meta.has_more`; `cursor()` follows `next_cursor`; both stop on an empty page. (unit)
5. `events()` parses SSE frames, resumes with `last_event_id`, backs off to 30 s. (unit)
6. Script client (no cookie/Origin) reaches `_events`, `_me`, `_inbox`; a cookie or Origin keeps the 403. (Go test)

## Research

- [x] For larger features: run `/research` to create a structured research doc
- [x] Searched for existing libraries that solve this problem
- [x] Checked codebase for similar patterns or reusable code
- [x] Looked for reference implementations in other projects
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** RES-DGEH3TZ

**Existing Solutions:** openapi-typescript (types; the runtime uses plain
fetch to keep zero deps, types come from openapi-typescript's `paths`),
`frontend/src/api/errors.ts` (classifier), `entities.ts` listAll (paging).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** See TKT-FGUNTSW plan. Deviation: the CSRF exemption
follows the batch/records precedent (every identity mode, no-browser shape
required) instead of requiring a verified JWT; the data routes are already
exempt in every mode, so a JWT condition on these reads adds no protection.

**Files to modify:** `internal/dataentry/middleware_security.go`, new test;
`frontend/packages/rela-client/**`; `frontend/package-lock.json`.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Server responses (untrusted JSON, parsed
defensively); `baseUrl` (origin allowlist of one).

**Security-Sensitive Operations:** Token attach: see the threat model in
TKT-FGUNTSW.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** As acceptance criteria, vitest with a stub fetch.

**Edge Cases:** empty page with has_more, non-JSON error body, SSE frame split
across chunks, multi-line `data:`, abort during reconnect wait.

**Negative Tests:** cross-origin path, redirect, repeated 401.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** API drift between client and server: package lives in the monorepo.
Effort: l.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** package README; docs/server-security.md exemption
list.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-JLS1HLG, RR-07R3AM2, RR-MS36JLI, RR-U4UCTVZ,
RR-WLKBHJI, RR-0CH7VQ9, RR-PLEY281
