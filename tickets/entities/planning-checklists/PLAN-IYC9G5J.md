---
id: PLAN-IYC9G5J
type: planning-checklist
title: 'Planning: Test the recorded channel shape check on postgres'
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Understanding

- [x] Problem/requirements clearly understood
- [x] Scope defined (what's in/out documented below)
- [x] Acceptance criteria documented with specific test scenarios

**Scope:** one test file; no production code.

**Acceptance Criteria:** see the ticket.

## Research

- [x] ~~For larger features: run `/research`~~ (N/A: one test)
- [x] ~~Searched for existing libraries that solve this problem~~ (N/A: one test)
- [x] Checked codebase for similar patterns or reusable code
- [x] ~~Looked for reference implementations in other projects~~ (N/A: one test)
- [x] Reviewed relevant rela concepts for prior art

**Existing Solutions:** `TestRealtime_BootRefusesRecordedShapeChange` and
`newOnDisk` with a fixed `backendtest.DSN`, as in TKT-IXYJ6MB.

## Approach

- [x] Technical approach chosen and documented
- [x] Approach builds on existing patterns (not reinventing)
- [x] Alternatives considered (document why rejected)
- [x] Dependencies identified (packages, APIs, types)

**Technical Approach:** two builds over one DSN. Alternative: a postgres-only
test through `SharedBase.OpenAndAssemble`. Rejected, because one test for every
build covers more.

## Security Considerations

- [x] ~~Input sources identified~~ (N/A: test code only)
- [x] ~~Input validation approach defined~~ (N/A: test code only)
- [x] ~~Security-sensitive operations identified~~ (N/A: test code only)
- [x] ~~Error handling doesn't leak sensitive information~~ (N/A: test code only)

## Test Plan

- [x] Test scenarios documented for each acceptance criterion
- [x] Edge cases identified and documented
- [x] Negative test cases defined (invalid input, error conditions)
- [x] Integration test approach defined (not just unit tests)

**Test Scenarios:** the test itself is the negative case: the second build must
fail with the cardinality error.

## Risk Assessment

- [x] Technical risks assessed with mitigations
- [x] ~~Security risks assessed~~ (N/A: test code only)
- [x] Effort estimated (xs/s/m/l/xl)

**Risks:** none beyond test time.

## Documentation Planning

- [x] ~~User-facing docs identified~~ (N/A: test code only)
- [x] ~~Docs-checklist will be created when entering implementation~~ (N/A: test
code only)

## Design Review

- [x] ~~Run `/design-review` before starting implementation~~ (N/A: one test)
- [x] ~~All critical/significant findings addressed in plan~~ (N/A: no design
review)
