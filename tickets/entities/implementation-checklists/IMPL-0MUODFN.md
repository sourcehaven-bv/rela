---
id: IMPL-0MUODFN
type: implementation-checklist
title: 'Implementation: Validation on faced types: one finding per face and related() never runs'
started: "2026-12-12"
completed: "2026-12-12"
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

**Verification Evidence:** Built `rela` from this branch and ran the
reproduction fixture (procedure with concept and adopted faces; PROC-1 both
faces with a task, PROC-2 both faces without, PROC-3 concept only with a task,
PROC-4 adopted only without).

- `rela analyze schema --threshold=10`: procedure (4 instances).
- `rela analyze validations` and `rela validate --check=validations`: the
`per: entity` Lua, `relations:` and `related()` rules each list PROC-2@adopted
and PROC-4@adopted once; PROC-1 and PROC-3 are not listed.
- A content-scoped `related()` stays a startup error, as on develop.
- HTTP `_analyze`: a draft-only reader gets draft-face findings and a
load error for a `related()` rule; tests pin both.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
