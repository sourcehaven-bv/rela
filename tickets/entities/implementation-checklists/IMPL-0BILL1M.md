---
id: IMPL-0BILL1M
type: implementation-checklist
title: 'Implementation: Roll-up avg function'
started: "2026-12-20"
completed: "2026-12-20"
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: no user surface; covered by the automated tests below)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Automated: storetest avg + avg_edges pass on memstore
(RollupGeneric), sqlitestore and pgstore (local PostgreSQL);
TestCompile_Avg/AvgRejects; TestRollups_Avg (hidden rows and hidden values left
out); metamodel shape tests. Manual: a scratch project with the built CLI, three
tasks cost 1.00/2.50/4.25 linked to a project, shows avg_cost 2.5833. Integer
CLI values are stored as text and skipped by every integer roll-up; filed
BUG-DZ7IKGN. Lint, comment-lint, commentbody, arch-lint and plimsoll clean.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
