---
id: IMPL-HZ7IAIM
type: implementation-checklist
title: 'Implementation: Case-only rename deletes the entity file on a case-insensitive disk'
started: "2026-12-15"
completed: "2026-12-15"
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

- [x] ~~Using fixture builders or factories for test data~~ (N/A: tests use entity.New and a shared disk table)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Reproduced on macOS: the new case-only tests fail on
the old code on both the case-insensitive fake and a real temp directory, and
pass with the fix. TestConformance_CaseInsensitiveDisk fails on the old code
(RenameToOwnCaseVariantIsAllowed, RenameToOwnCaseVariantKeepsContent) and passes
with the fix. Same-id rename lost the file on the old code; now kept.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
