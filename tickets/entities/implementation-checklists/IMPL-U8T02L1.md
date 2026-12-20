---
id: IMPL-U8T02L1
type: implementation-checklist
title: 'Implementation: TestProposalSweep_ConcurrentWrites gives fsstore a shorter sweep wait than production'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Development

- [x] Unit tests written for new code (TestProposalSweep_KeepsAPendingRename)
- [x] ~~Integration tests written (test full flow, not just units)~~ (N/A: test-only change; the tests already run the production wiring)
- [x] Happy path implemented
- [x] Edge cases from planning handled (database tiers follow the rename; fs waits LongLook)
- [x] ~~Error handling in place (errors surfaced, not swallowed)~~ (N/A: no production code changed)

## Test Quality

- [x] Using fixture builders or factories for test data (keeperProject helpers)
- [x] No hardcoded values in assertions when object is in scope
- [x] Only specifying values that matter for the test
- [x] Interpolated values constructed from objects, not hardcoded
- [x] Property comparisons use original object, not hardcoded strings

## Manual Verification

- [x] Feature manually tested end-to-end (reproduction with injected delays)
- [x] Each acceptance criterion verified with test scenario from planning
- [x] Edge cases manually verified (fs and sqlite tags; postgres in CI)

**Verification Evidence:** With a 300 ms sleep in ProposalKeeper.EntityRenamed
and 60 ms between ticks, the old test failed 1 of 5 runs with L-4 missing; the
fixed test passed 10 of 10. Without the delays it passed 10 of 10 on fs and 3 of
3 with -tags sqlite.

## Quality

- [x] Code follows project patterns (check similar code) (other sweep tests use p.wait())
- [x] ~~Checked for DRY opportunities~~ (N/A: two-line change in one test)
- [x] No security issues introduced
- [x] ~~No silent failures (errors logged AND returned)~~ (N/A: test-only change)
- [x] No debug code left behind (injected delays reverted)
