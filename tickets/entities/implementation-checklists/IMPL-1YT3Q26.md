---
id: IMPL-1YT3Q26
type: implementation-checklist
title: 'Implementation: Relation param for named queries'
started: "2026-12-16"
completed: "2026-12-16"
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
- [x] ~~No hardcoded values in assertions when object is in scope~~ (N/A: the cases name the fixture ids they expect)
- [x] Only specifying values that matter for the test
- [x] ~~Interpolated values constructed from objects, not hardcoded~~ (N/A: no interpolated values)
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] ~~Feature manually tested end-to-end~~ (not done: covered by handler, router and live tests; see below)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (not done by hand: each edge case has a test)

**Verification Evidence:** every test in the threat table passes on the memory
store, SQLite and PostgreSQL, except `TestQueryParam_RelationAsOf`, which runs on
SQLite and PostgreSQL only because the memory store has no history.

The tests fail, as they must, for each of these faults made on purpose: ids that
all miss read as "not narrowed", the typed read drops the param, the grouped
read drops it, the read of several types drops it, a hidden id is an error, and
the id limit is raised.

Not checked by hand on a running server. The tests read through the handlers,
and the live test through the router.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
