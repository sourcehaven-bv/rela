---
id: IMPL-S81LKBZ
type: implementation-checklist
title: 'Implementation: A read in the past judges a relation branch by a reused entity id'
started: "2026-12-13"
completed: "2026-12-13"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: the conformance suite runs the real stores)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** `ACLGateTellsAReusedIDApart` asks the list, the
single read and the reference evaluator. It covers incoming and outgoing
relations, branches, an absent relation, the endpoint of a traversal and a
property name that SQLite cannot render. The ids are: deleted and used again,
the same without a delete version, the same after a case-only rename, deleted
with an older entity renamed onto the id, kept, kept with one face made again,
and renamed before the instant (edited since, and not edited since).

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
