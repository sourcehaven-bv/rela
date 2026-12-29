---
id: BUGA-84552PJ
type: bug-analysis-checklist
title: 'Analysis: Failed assembly leaks mail, GC and soft-delete goroutines'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Reproduction
- [x] Exercise a failed flow build after workers start. Check for leaked goroutines. The current base already defers a stop on error so the original leak is not expected to reproduce.

## Root Cause
- [x] Historical code left startup cleanup to a successful Services.Close. The existing fix duplicates the mail and GC shutdown list in two paths.

## Fix Planning
- [x] Share ownership of the three callbacks between failed startup and normal close. Keep outer shutdown order and sync.Once. Add a failed-build regression and a concurrent shutdown test. No new external access.
