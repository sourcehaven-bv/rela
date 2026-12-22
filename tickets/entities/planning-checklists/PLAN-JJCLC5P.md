---
id: PLAN-JJCLC5P
type: planning-checklist
title: 'Planning: Incoming relation fields in view properties sections'
started: "2026-12-22"
status: done
completed: "2026-12-22"
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: `direction` on a relation field, its validation, the read, the verdicts on the wire, docs. Out: the web app, and `_relations` for incoming edges in general.

**Acceptance Criteria:**

1. An incoming field shows the readable sources and leaves out the others.
2. `creatable` and `removable` give the permission of the PATCH, not cardinality. True means that no check on permission refuses an add of any source type, or a remove of any shown source. A full field (`max_incoming`) still refuses an add alone with 422; `remove` and `add` in one PATCH replace the source. False means that at least one source type or shown source is refused, or that the server cannot decide.
3. Both are present on every incoming field, and false when the server cannot decide.
4. A wrong direction, relation or `style_from` is a load error.
5. An outgoing field keeps its wire.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: small change on existing code)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: no library applies)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: the pattern exists in this repository)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `linkableFrom` (one known source), `incomingOrderMovable` (stored edges) and `acl.RelationWriteReach` (every stored row).

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** The read reuses `relationColumnTargets` and `visibleHeaders` with an explicit direction. `incomingFieldVerdicts` asks the affordance gate and the ACL that the PATCH asks. Without a known source, every source type must allow the write. Writes keep the PATCH with the inverse name. Rejected: serving no verdict and letting the web app try, because a user then sees a picker that always fails. Rejected: a verdict that is true when some source allows it, for the same reason.

**Files to modify:** internal/dataentryconfig/{config,validate}.go, internal/httpapi/{sections,incoming_field}.go, pkg/apiwire/v1/responses.go, docs.

## Security Considerations

- [x] Input sources identified (user input, config, external APIs)
- [x] Input validation approach defined (allowlist preferred over blocklist)
- [x] Security-sensitive operations identified (file access, auth, crypto)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** View config, checked at load. A bad value is a load error.

**Security-Sensitive Operations:** The read gate on the sources, and the verdicts. A hidden source must not change the field.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** TestIncomingField_VerdictsMatchTheWrite (AC 1, 2), TestIncomingField_UnreadableSource (AC 1, 3), TestIncomingField_UndecidableIsFalse (AC 3), TestIncomingField_HiddenSourceBesideReadable (AC 1), TestIncomingField_FullFieldIsReplacedInOnePatch (AC 2), TestValidateSectionRelationFields and TestValidateSectionRelationFields_IncomingContentScope (AC 4), TestIncomingField_OutgoingHasNoVerdicts (AC 5).

**Edge Cases:** No edges; no inverse; two source types; a content-scoped relation from a type with faces (refused at load, as the field would always be empty); a `when:` grant; a past version.

**Negative Tests:** A reader, a writer of the target only and a grant the role does not hold get false, and the PATCH is a 403.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A verdict that differs from the write. The tests send the PATCH beside each verdict.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** docs/data-entry.md, docs/data-entry/api-reference.md.

## Design Review

- [x] Run `/design-review` before starting implementation
- [x] All critical/significant findings addressed in plan

**Design Review Findings:** An independent design review found that the field needs an explicit write verdict (finding 2). It is in the approach.
