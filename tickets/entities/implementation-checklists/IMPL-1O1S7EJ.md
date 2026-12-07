---
id: IMPL-1O1S7EJ
type: implementation-checklist
title: 'Implementation: Grouped reads: per-group summaries and relation keys'
started: "2026-12-04"
completed: "2026-12-04"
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
- [x] ~~Edge cases manually verified~~ (N/A: server-side edge cases; covered by tests)

**Verification Evidence:**
- AC 1: `TestListGroups_SummariesFoldEveryRowOfAGroup` (per_group=1, summaries over 8 and 4 rows).
- AC 2: `TestListGroups_SummaryFoldsOutValuesAPolicyHides` (real policy: sum 5 of the two visible values, partial; the other group not partial), `TestListGroups_SummaryLeavesOutHiddenValues`.
- AC 3: `TestListGroups_RefusesInvalidSummaries` (10 refused shapes, including 9 summaries and a repeat).
- AC 4: `TestListGroups_ByRelationGroupsByServedTarget`, `TestListGroups_ByRelationHidesUnreadableTargets`, `TestListGroups_RefusesManyValuedOrMixedRelationKeys`.
- AC 5: `TestQueryBudget_GroupedCountSummaryIsOneRead` and `_SQLite` (scale-free), `TestListGroups_CountSummaryMatchesGroupTotals`; `TestQueryBudget_GroupedGoPathCallsAreConstant` for the Go-path shapes.
- End to end: during the Halyard port the kanban board lens drew column summaries and `columns_from` boards from this read on the demo project, with the SPA's counts.
- `go test ./internal/httpapi/... ./internal/dataentryconfig/... ./pkg/... ./internal/archguard`, sqlite-tagged grouped tests, golangci-lint, arch-lint, comment gates.

## Quality

- [x] Code follows project patterns (check similar code)
- [x] Checked for DRY opportunities — repeated literals, expressions, or
patterns extracted to a helper / constant / type where it sharpens the contract
(don't extract for its own sake; AGENTS.md "three similar lines is better than a
premature abstraction" still holds)
- [x] No security issues introduced
- [x] No silent failures (errors logged AND returned)
- [x] No debug code left behind
