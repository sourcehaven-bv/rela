---
id: IMPL-GV3S0FW
type: implementation-checklist
title: 'Implementation: Judge relation rules with template defaults in the web API and for row references'
started: "2026-12-16"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] ~~Unit tests written for new code~~ (N/A: the change is on request paths; tested through the router and the manager)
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: router tests drive the same requests)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: covered by router tests, see evidence)

**Verification Evidence:**
TestRelationRules_WebCreateJudgesTemplateDefaults: relations in the body, a
computed value and a rows reference fail on develop (201, the entity stored)
and answer 403 with nothing stored with the change; the caller's value cases
stay allowed. The batch cases skip on fs (no atomic batch) and run in the
postgres CI job.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
