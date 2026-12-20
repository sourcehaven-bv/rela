---
id: IMPL-FMWHP0F
type: implementation-checklist
title: 'Implementation: RelationPredicate.Depth silently clamps to 5 — make the cap explicit in the API'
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

- [x] ~~Feature manually tested end-to-end~~ (N/A: store-level refusal with no user surface; covered by conformance tests on every backend)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**
`TestConformance/GraphQuery/Depth_above_cap_is_refused` and
`.../VisibleSearch/FieldScope/.../grant_deeper_than_the_relation_cap_is_refused`
pass on memstore, fsstore, sqlitestore and pgstore (local PostgreSQL). Graph
differential passes on pg with depths limited to the cap. Gantt httpapi tests
pass.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
