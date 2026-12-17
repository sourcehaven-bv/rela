---
id: IMPL-88W3I11
type: implementation-checklist
title: 'Implementation: Entity page tabs: scope rows along a relation path or recursively'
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
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified

**Verification Evidence:**

Manual, `rela-server` (fs) on a scratch project in `.ignored/manual`: initiative
INI-1 contains PRJ-1 (TSK-1, TSK-2) and PRJ-2 (TSK-5); TSK-2 → TSK-3 → TSK-4 →
TSK-6 → TSK-2 is a subtask cycle; INI-2 holds TSK-7. Tab `scope: {along:
[contains, has-task, subtask*], max_depth: 6}`:
- `GET /api/v1/tasks?scope_page=initiative&scope_tab=all&anchor=INI-1` →
TSK-1..TSK-6, total 6 (cycle visited once).
- with `filter[status]=done` → TSK-3 only.
- the kanban tab with `group_by=status` → groups done (TSK-3) and unset (5).
- anchor INI-2 → TSK-7 only; anchor INI-NOPE → 404.
- `rela validate` refuses the tab without `max_depth` ("a repeated segment
needs max_depth, from 1 to 32").

Automated:
- storetest `Rollup/along/descendants` on memstore, fsstore, sqlitestore and
pgstore (local postgres): fan-out down a tree, chained segments, a cycle, a
hidden intermediate, depth cap, empty-And Counts with Visits.
- visibility `TestRollups_Reach` (descendants, depth, chain end, hidden
project hides its tasks, unreadable intermediate or row type, over cap) and
`TestRollups_ReachBudget` (same calls at 10 and 50 reached rows;
`AssertScaleFree` over 100 vs 1,000 unrelated padded entities).
- httpapi `TestPageScopeWalk_*`: descendants with cycle, depth cap, filters,
hidden intermediate under a real ACL policy (TKT-006 readable but not listed or
counted), 422 over cap, prev/next position, sidebar wire;
`TestEntityDashboard_WalkScope`; `TestPageScope_TabLinks` walk cases.
- dataentryconfig: unmarshal and every validation error of the plan.
- SPA: PageView passes the page scope for an `along` tab; such a tab is
never relation-ordered. vitest + vue-tsc green.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
