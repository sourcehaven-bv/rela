---
id: IMPL-5WSI927
type: implementation-checklist
title: 'Implementation: @sourcehaven-bv/rela-client TypeScript SDK with pluggable auth'
started: "2026-11-30"
completed: "2026-11-30"
status: done
---

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

## Test Quality

- [x] ~~Using fixture builders or factories for test data~~ (N/A: stub fetch responses are one-line literals)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** headless rela-server on examples/todo-app: `curl
/api/v1/_me` with no headers 200, with Cookie 403, with foreign Origin 403. `npm
run contract` generated types from the live spec, typechecked a typed client,
and passed 4 tests (typed list + pages, NotFoundError, `_me` + `_actions`,
`_events` stream) as a script client. 30 unit tests cover AC 1-5; Go table test
covers AC 6.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
