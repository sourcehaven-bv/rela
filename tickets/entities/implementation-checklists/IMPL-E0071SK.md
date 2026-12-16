---
id: IMPL-E0071SK
type: implementation-checklist
title: 'Implementation: Answer a refused CalDAV move so the client does not drop the to-do'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: the change is a handler branch; it is tested through the CalDAV router)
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no CalDAV client on this machine; router tests drive the same PUT requests)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by router tests, see evidence)

**Verification Evidence:**
TestCalDAV_RefusedJoin (a bound, a relation rule, a member under a new href,
a stale edit does not move the to-do back) fails on develop for the refusal
cases and passes with the change. TestCalDAV_RelationRules and the full
internal/httpapi suite pass.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
