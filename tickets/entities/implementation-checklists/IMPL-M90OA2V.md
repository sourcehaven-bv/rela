---
id: IMPL-M90OA2V
type: implementation-checklist
title: 'Implementation: Property triggers never fire on non-string values'
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (TestPropertyTrigger_NonStringValues)
- [x] Integration tests written (test full flow, not just units) (TestPatch_IntegerPropertyFiresTrigger drives the PATCH handler, entity manager and trigger engine)
- [x] Happy path implemented
- [x] Edge cases from planning handled (absent to set, set to absent, int64 vs float64, lists, booleans)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: pure comparison with no error path)

## Test Quality

- [x] Using fixture builders or factories for test data (meter() helper and appbuildtest)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no interpolated values asserted)
- [x] ~~Property comparisons use original object, not hardcoded strings~~ (N/A: assertions are on fired script names)

## Manual Verification

- [x] Feature manually tested end-to-end (through the HTTP handler test against an in-memory app; no browser run)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified (table cases)

**Verification Evidence:** Both new tests fail on develop and pass with the fix.
go test over flowcfg, httpapi, entitymanager and appbuild passes; golangci-lint
clean on the changed packages.

## Quality

- [x] Code follows project patterns (check similar code) (uses entity.SameValue, shared with flowengine)
- [x] Checked for DRY opportunities (the JSON-equal helper lives in entity.SameValue and both engines use it, so nothing is duplicated; see RR-FLZAAAB) — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced (comparison only; no new input surface)
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: no error path)
- [x] No debug code left behind
