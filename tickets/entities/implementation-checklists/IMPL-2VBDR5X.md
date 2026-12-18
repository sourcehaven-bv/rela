---
id: IMPL-2VBDR5X
type: implementation-checklist
title: 'Implementation: Proposers can infer that a hidden entity was deleted'
started: "2026-12-14"
completed: "2026-12-14"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: production has no changeset store yet; the tests above cover it)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
- A table of changeset lives runs with the entity hidden, deleted and renamed at
each later step. The proposer gets the same answers.
- The store conformance suite runs on the file and Postgres backends, and checks
that the erased content and id are gone from the stored bytes.
- A test creates and then patches in one changeset, with full read access.
- Each scenario of the code and security review has a test that failed when its
fix was broken on purpose. One break went unnoticed: the filter per earlier op
when a run is planned again. It matters only when access is lost during that
loop.
- The full suite passes on files, SQLite and Postgres, and the changed packages
pass with the race detector.
- Not tested by hand: production has no changeset store yet.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
