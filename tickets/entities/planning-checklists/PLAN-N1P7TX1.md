---
id: PLAN-N1P7TX1
type: planning-checklist
title: 'Planning: Guide: typed TypeScript client from the OpenAPI spec'
started: "2026-11-29"
completed: "2026-11-29"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: a guide for openapi-typescript + openapi-fetch, verification of
the spec with a generated client, small spec fixes the verification shows. Out:
an SDK package (separate session).

**Acceptance Criteria:**
1. A client generated from a running server's spec lists, creates and updates an entity with no type casts.
2. The guide covers auth (proxy header, JWT, cookie), problem+json errors and paging; `mkdocs build --strict` passes.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: docs guide for two established libraries)
- [x] Searched for existing libraries that solve this problem (openapi-typescript, openapi-fetch)
- [x] Checked codebase for similar patterns or reusable code (GUIDE-restish)
- [x] ~~Looked for reference implementations in other projects~~ (N/A: library docs suffice)
- [x] Reviewed relevant rela concepts for prior art (rest-api)

**Research Doc:** N/A

**Existing Solutions:** GUIDE-restish documents the spec for restish; this guide
mirrors its structure.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (an SDK package; deferred to its own session)
- [x] Dependencies identified (none added to rela)

**Technical Approach:** Run rela-server on a tutorial project, generate types,
run a script. Fix in internal/openapi: PATCH body required properties and
defaults, filter placeholder params as one deepObject param, list 400 response.

**Files to modify:** internal/openapi/{paths,schemas,types}.go, golden OpenAPI
files, docs-project guide, docs/data-entry/api-reference.md, site/mkdocs.yml.

## Security Considerations

- [x] Input sources identified (none new; spec describes existing endpoints)
- [x] ~~Input validation approach defined~~ (N/A: no new input handling)
- [x] Security-sensitive operations identified (auth section checked against server-security.md)
- [x] Error handling doesn't leak sensitive information (no change)

**Input Sources & Validation:** None new.

**Security-Sensitive Operations:** None changed.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** 1: tsc + run script against a live server. 2: mkdocs strict
build.

**Edge Cases:** Operator filters, soft validation warnings, 404 problem.

**Negative Tests:** Unknown id gives 404 problem+json; invalid enum gives 201
with warnings.

## Risk Assessment

- [x] Technical risks assessed with mitigations (spec change pinned by unit tests and goldens)
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (s)

**Risks:** Clients that sent the literal `filter[property]` param break; that
never worked.

## Documentation Planning

- [x] User-facing docs identified (new guide, API reference link)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: the change is the docs)

**Documentation Impact:** new docs/typescript-client.md,
docs/data-entry/api-reference.md.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: docs plus a schema-description fix; no new endpoint or behavior)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review)

**Design Review Findings:** N/A
