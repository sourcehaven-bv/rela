---
id: IMPL-ZOMWRDI
type: implementation-checklist
title: 'Implementation: Apply accepted changeset ops in one transaction'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: nothing calls Apply yet; the tests run it through the real services)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] ~~Edge cases manually verified~~ (N/A: the tests cover them)

**Verification Evidence:**
- `changeset_apply_test.go`: every kind of op, chains with changes left out or
edited, already applied ops, joint rules, refusals, retries, versions,
provenance and follow-ups, on memstore, fsstore, sqlite and postgres. Postgres
also runs with two stores on one schema, and with a pool of two connections.
- `internal/appbuild/changesetapply_test.go`: permissions and conditions through
the production wiring on fsstore, sqlite and postgres.
- The tests for the review findings were checked by taking fixes out: the last
  face, the guard, the trigger rights, the clears, the versions, the undo on
  panic, the editors, the rule errors, the order of errors and the blamed op. A
  test failed each time.
- Not tested: the time limit of the transaction.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
