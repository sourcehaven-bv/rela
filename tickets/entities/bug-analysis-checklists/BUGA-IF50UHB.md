---
id: BUGA-IF50UHB
type: bug-analysis-checklist
title: 'Analysis: Changeset store: expiry unchecked on decisions and caps bypassed by withdrawing'
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented: `DecisionChecksExpiry`, `WithdrawFreesNoCap` and `StaleFreesNoCap` in `proposalstest`
- [x] Environment/conditions noted: both backends, no caller yet

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] ~~Systemic cause explored (why4-5)~~ (N/A: why3 is a missing conformance case, now added)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues: a changeset whose ops all go stale freed cap room the same way; a claim could outlast its changeset
