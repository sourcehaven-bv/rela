---
id: PLAN-EATFFR6
type: planning-checklist
title: 'Planning: RelationPredicate.Depth silently clamps to 5 — make the cap explicit in the API'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: one exported cap `store.MaxRelationDepth`; every GraphQuery entry
point refuses a relation predicate whose `Depth` or `EntityDepth` exceeds it;
`graphquerynaive.DepthCap`, `acl.DepthCap` and the gantt round depth point at
it. Out: search field-scope grants outside GraphQuery keep the clamp as a
backstop.

**Acceptance Criteria:**
1. A GraphQuery with `HasInbound.Depth = 6` fails with `store.ErrInvalidQuery` on every backend (storetest case).
2. Same for `EntityDepth = 6`, and for a predicate inside `Related` and a `Where` relation leaf.
3. `Depth = MaxRelationDepth` still runs.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: small refactor)
- [x] ~~Searched for existing libraries~~ (N/A: internal constant)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal constant)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `store.MaxAlongDepth` and `store.MaxCondDepth` are
exported caps that `ValidateCond`/`AlongWalk.Validate` refuse with
`ErrInvalidQuery`. `graphquerynaive.CheckEndpointShape` is the shape check every
backend runs.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Add `store.MaxRelationDepth = 5` next to
`RelationPredicate`. `checkEndpointShape` refuses `Depth` or `EntityDepth` above
it. Alias the other constants to it. Keep `cappedDepth` as a backstop for paths
that do not validate. Alternative "export the cap only" rejected: an over-cap
literal would still quietly return a subset.

**Files to modify:** internal/store/graphquery.go,
internal/store/graphquerynaive/naive.go, internal/acl/internals.go,
internal/httpapi/gantt_handler.go, internal/store/{pg,sqlite}store/graph*.go
comments, storetest.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** Depth comes from code (ACL pins it to the cap,
gantt uses 5), not from user input. The check refuses a bad query instead of
returning a partial ACL answer.

**Security-Sensitive Operations:** ACL read filtering uses these predicates;
refusing is fail-closed.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** storetest conformance case run by every backend, plus the
graph differential limited to the cap.

**Edge Cases:** depth exactly at the cap; negative depth (still treated as 0).

**Negative Tests:** Depth 6 and EntityDepth 6 refused.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A caller passing over-cap depth now errors. Mitigation: audited
production callers (acl, gantt) stay within the cap. Effort: s.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: internal refactor)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: refactor ticket)

**Documentation Impact:** N/A - Internal change, no user-facing docs needed

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: small internal refactor; design checked inline against the existing MaxCondDepth/MaxAlongDepth pattern)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** none
