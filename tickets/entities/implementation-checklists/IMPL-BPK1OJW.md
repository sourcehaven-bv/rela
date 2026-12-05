---
id: IMPL-BPK1OJW
type: implementation-checklist
title: 'Implementation: Form sends rows edits as row ops'
started: "2026-12-05"
completed: "2026-12-05"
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

**Verification Evidence:**
- `e2e/tests/rows-concurrent.spec.ts` passes; with the row-op path disabled it fails (the second page's PATCH is refused), so it discriminates. Logged PATCH body: `{"rows":{"checklist":[{"op":"update","key":"…","values":{"item":"one (first)"}}]}}`.
- `useAutoSave.rows.test.ts`: op body, mixed batch with preconditions, held-field base, keyless fallback, 422 invalid_row_op re-read, other 422.
- `rowOps.test.ts`: every diff is applied with a copy of the server semantics and must equal the local list.
- Full frontend suite: 7231 passed. `forms.spec.ts` e2e passes with the fixture change.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
