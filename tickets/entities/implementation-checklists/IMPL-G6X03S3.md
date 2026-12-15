---
id: IMPL-G6X03S3
type: implementation-checklist
title: 'Implementation: Copy guard skips a rule whose when: fails'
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
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: the expected codes and messages are the contract)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: the assertions are on codes and messages)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: the assertions are on codes and messages)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: the tests send the copy through the HTTP handler)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

- `TestSelectorEvalErrorIsReported` and `TestCopyChecks_FailingSelectorRefuses`
fail without the fix: the copy returned 200.
- `TestCopyChecks_SourceOfAnotherType`: with only the source check removed, the
guard still refuses the copy.
- `TestCheckGuard_RuleNotDecided`, `TestCheckRules_GuardRuleThatNeverRuns` and
`TestCheckRules_GuardTypedListClause` cover the gaps the reviews found.
- `TestCopyChecks_GraphRules`: `relations:` and `related(...)` count the copied
face only. A role that reads the source type only on a named face was tried by
hand: `related(...)` refuses and `relations:` works, as the guide says.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
