---
id: IMPL-L75DQYI
type: implementation-checklist
title: 'Implementation: A filter on a list of numbers, dates or booleans reads the list as empty'
started: "2026-12-13"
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
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: the verdict is the contract)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: the verdict is the contract)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: the tests run the clauses through the engines that use them)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

`TestMatchList_ElementTypes`, `TestEngine_WhenCondition_DateListVariable` and
`TestRelationConstraint_WhereOnTypedValues` pass, and cover a clause from the
schema to its verdict.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
