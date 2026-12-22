---
id: IMPL-BVO5KYS
type: implementation-checklist
title: 'Implementation: Invalid text in a property answers 500 instead of 422'
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** rela-deck on Postgres, create with a NUL in a unique
property: 500 before the fix, 422 naming the property after it. The rela-deck
contract test, which compares its fake API with the server on random requests,
passed three times on the memory store. TestWrite_InvalidTextIs422 and
TestWrite_InvalidRelationTextIs422 drive create, PATCH and relation meta.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
