---
id: IMPL-VIUE67B
type: implementation-checklist
title: 'Implementation: Property triggers fire on a decimal list whose values did not change'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (list cases in TestPropertyTrigger_NonStringValues)
- [x] Integration tests written (test full flow, not just units) (TestPatch_DecimalListTrigger drives the PATCH handler, entity manager and trigger engine)
- [x] Happy path implemented (a rewritten decimal list fires nothing)
- [x] Edge cases from planning handled (changed, reordered, longer, malformed and float64 elements, and a list replaced by one value)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: pure comparison with no error path)

## Test Quality

- [x] Using fixture builders or factories for test data (typedTriggerPatch and the meter helper)
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: assertions are on fired script names and the note a trigger sets)
- [x] Only specifying values that matter for the test (each case sets one property)
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no interpolated values asserted)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: no property is compared with an object)

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (N/A: the PATCH handler test covers the full path; no browser run)
- [x] Each acceptance criterion verified with test scenario from planning (see evidence)
- [x] ~~Edge cases manually verified~~ (N/A: covered by the table cases)

**Verification Evidence:** With the old engine.go, three table cases and
TestPatch_DecimalListTrigger fail. With the fix they pass.

## Quality

- [x] Code follows project patterns (check similar code) (same decimal rule as a single value, with the JSON fallback)
- [x] Checked for DRY opportunities — repeated literals, expressions, or (sameDecimal is shared by the single value and the list path)
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced (comparison only; no new input surface)
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: no error path)
- [x] No debug code left behind (checked in the diff)
