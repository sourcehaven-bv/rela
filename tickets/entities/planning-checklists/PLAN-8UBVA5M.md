---
id: PLAN-8UBVA5M
type: planning-checklist
title: 'Planning: Relation POST answers warnings and version tokens'
started: "2026-12-03"
status: done
---


<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the per-edge `POST .../relations/{rel}` answers a JSON 201
body and an `ETag`. Out: the relations field of entity create/PATCH (already
answers warnings and `_versions`), the batch endpoint, the frontend.

**Acceptance Criteria:**
1. The 201 body carries `from`, `type`, `to` and the caller's view of `meta`.
2. Undeclared or mistyped meta yields `warnings` with `code` and `path`
   `/meta/<key>`; the edge is still created.
3. `relations_version` equals the `_versions.relations` a following GET of
   the path entity serves, and a PATCH with it in `preconditions.relations`
   succeeds.
4. The `ETag` header is accepted as `If-Match` by the relation PATCH.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small change; RES-YX09WX4 covers the SDUI context)
- [x] ~~Searched for existing libraries~~ (N/A: wire change inside an existing handler)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: follows the relation PATCH response)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A (context in RES-YX09WX4)

**Existing Solutions:** relation PATCH response and `relationView`
(write_handler.go), `collectEdgeWarnings` (relations_modern.go),
`currentVersions` and `fieldVersionsOf` (fieldversions.go, TKT-JOD7Y24).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** After `CreateRelation`, compute the edge ETag with
`relationView` on the same source row the PATCH uses, the warnings with
`collectEdgeWarnings` on the request meta, and the path entity's relations
token with `currentVersions`. Answer a new `v1.RelationCreated`. A failed
token read logs and omits the token rather than failing a committed write.
Alternative rejected: return the full entity `_versions` (larger, and the
other tokens do not change).

**Files to modify:** internal/httpapi/write_handler.go,
pkg/apiwire/v1/responses.go, a new test file, docs/data-entry/api-reference.md.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Request body `id`, `meta`, `direction`,
validated as before. Warnings echo only caller-supplied keys and schema names.

**Security-Sensitive Operations:** Both tokens hash the caller's redacted
view only. Meta is redacted by `relationView`. Error paths are unchanged.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** HTTP tests through the app router: one per criterion.

**Edge Cases:** no meta (no `meta`, no `warnings`); unknown meta key;
mistyped meta; incoming direction.

**Negative Tests:** a stale `relations_version` after a second edge is
added gives 412.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** Clients that assumed an empty body: none found (frontend,
remotesync). Effort: s.

## Documentation Planning

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/data-entry/api-reference.md, "A single relation".

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** RR-90ELX7I, RR-3KA4KV5, RR-882I7QS (all minor, addressed).
