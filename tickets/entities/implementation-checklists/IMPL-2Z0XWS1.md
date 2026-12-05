---
id: IMPL-2Z0XWS1
type: implementation-checklist
title: 'Implementation: Push date comparisons against today() and now() down to the store'
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code
- [x] Integration tests written (test full flow, not just units)
- [x] Happy path implemented
- [x] Edge cases from planning handled
- [x] Error handling in place (errors surfaced, not swallowed)

Tests: queryplan TestLowerCondition_DatesAgreeWithEvaluator (random
differential, Go vs store, at a read time of midnight and 15:30),
TestLowerCondition_DateLeaves, TestLowerCondition_DateDeclines; storetest
GraphCond/OrderDate (memstore, fsstore, sqlite, postgres) and graphdiff date
values (sqlite, postgres differential); mcp
TestListEntities_ConditionMatchesGoPath with six date filters for six ACL
principals (memory, sqlite, postgres); metamodel TestCanonicalDate;
entitymanager TestStoreDatesCanonically; datamigration TestCanonicalizeDates and
_Validate; predicatefns nil date ordered is false under LoweringSemantics.

## Test Quality

- [x] Using fixture builders or factories for test data
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:** Throwaway fs project with `taak.vervaldatum: date`,
real `rela mcp` over stdio, today = 2026-12-05 UTC:
- AC4: `rela create -P vervaldatum=2026-12-05T23:30:00+02:00` stored `"2026-12-05"`; `TBD` stored as is.
- AC1: `entity.vervaldatum < today()` → TAAK-001 (yesterday); `== today()` → TAAK-002; `<= today() and entity.status ~= 'gereed'` → TAAK-001, TAAK-002; `> now()` → TAAK-003 (tomorrow); `~= today()` → 001, 003, 004 (TBD).
- AC3: decline reasons pinned in TestLowerCondition_DateDeclines (no read time, == now(), datetime, custom format).
- AC2: random differentials pass on memory, sqlite and postgres 17 (local); a planted wrong mapping (`<` against now() as `< D`) fails 15 differential cases.
- AC5: TestCanonicalizeDates (rewrite, UTC across midnight, notes for `01/02/2026` and `TBD`, second run affects 0).
- `current_date` from the request does not exist; `today()` is the existing name and is documented in the tool description.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
