---
id: PLAN-DR08B6I
type: planning-checklist
title: 'Planning: Cardinality finding states an incoming bound without an inverse id'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** In: the sentence for an incoming bound whose `Inverse` is empty. Out:
outgoing bounds, bounds with an inverse id, and adding or renaming JSON or MCP fields.

**Acceptance Criteria:**
1. `min_incoming` and `max_incoming` without an inverse id say `incoming`.
2. Outgoing bounds and bounds with an inverse id keep their sentence.

## Research

- [x] ~~For larger features: run `/research` to create a structured research doc~~ (N/A: one-message wording change)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: no library renders this message)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: internal wording)
- [x] Reviewed relevant rela concepts for prior art

**Research Doc:** N/A

**Existing Solutions:** `describeRelationConstraint`
(`internal/validation/validation.go`) already writes `'contains' incoming` for
rule findings. Use the same words.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** Add `CardinalityViolation.IsIncoming()` beside `IsMin()`
and use it in `Message()`, the one method that the CLI, MCP and the analyze view
print. Rejected: deriving an inverse name, because the schema declares none.

**Files to modify:** `internal/schema/cardinality.go`, its message test, the
self-inverse test in `internal/analysis/analysis_test.go`, GUIDE-schema.

## Security Considerations

- [x] ~~Input sources identified (user input, config, external APIs)~~ (N/A: no new input)
- [x] ~~Input validation approach defined (allowlist preferred over blocklist)~~ (N/A: no new input)
- [x] ~~Security-sensitive operations identified (file access, auth, crypto)~~ (N/A: none touched)
- [x] Error handling doesn't leak sensitive information

**Input Sources & Validation:** None. The text adds only the bound's direction,
which is schema configuration.

**Security-Sensitive Operations:** None. Counts and read gating do not change.

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] ~~Negative test cases defined (invalid input, error conditions)~~ (N/A: no input can fail)
- [x] ~~Integration test approach defined (not just unit tests)~~ (N/A: all surfaces print the one method; checked by hand in the CLI)

**Test Scenarios:** Table test on `Message()` for min and max of each kind of
bound.

**Edge Cases:** A symmetric relation that is its own inverse has an empty
`Inverse` and says `incoming`.

**Negative Tests:** N/A

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] Security risks assessed (see Security Considerations)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** A script that matches the old sentence. Low: JSON output carries the
fields.

## Documentation Planning

For enhancements: identify what documentation needs updating.

- [x] User-facing docs identified (skip if internal refactor)
- [x] Docs-checklist will be created when entering implementation

**Documentation Impact:** GUIDE-schema, and the generated docs/schema.md.

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: wording change; reviewed as code instead)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design review run)

**Design Review Findings:** None
