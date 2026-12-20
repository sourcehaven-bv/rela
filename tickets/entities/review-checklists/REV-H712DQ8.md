---
id: REV-H712DQ8
type: review-checklist
title: Retrospective review of BUG-P3JGWR — Retry ladder is stamped from the run's start, so a slow failure retries in the past and the scheduler wedges
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] The scheduler failure and retry tests passed, including TestRun_FailureAdvancesLadder.

## Manual Review

- [x] Reviewed #1637. The slow failure test advances the clock by 30 minutes and checks that the first retry falls after the failure.
