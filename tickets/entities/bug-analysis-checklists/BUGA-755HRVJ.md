---
id: BUGA-755HRVJ
type: bug-analysis-checklist
title: 'Analysis: TestProposalSweep_ConcurrentWrites gives fsstore a shorter sweep wait than production'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally (a 300 ms sleep in ProposalKeeper.EntityRenamed and 60 ms between the test's ticks: 1 of 5 runs failed with L-4 missing, as in CI)
- [x] Minimal reproduction steps documented (rename an entity on fsstore, let the sweep look twice before the rename hook runs, with a clock that passes SecondLook between the looks)
- [x] Environment/conditions noted (fs tier only, the CI Test job; the database tiers record the retired id in the rename transaction)

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined (the test sweeper uses proposalSweepWait for its store and jumps the clock by it once the writes are done)
- [x] Regression test planned (TestProposalSweep_KeepsAPendingRename; the injected delay passes 10 of 10 runs after the fix)
- [x] Related areas checked for similar issues (the other sweeps in proposalkeeper_test.go use p.wait() or do not reach a second look; TestProposalSweep_Cost ticks once)
