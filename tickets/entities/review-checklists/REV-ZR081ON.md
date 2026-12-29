---
id: REV-ZR081ON
type: review-checklist
title: 'Review: Failed assembly leaks mail, GC and soft-delete goroutines'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Automated Checks
- [x] Architecture lint, package lint and targeted race tests passed. Confirmed the negative control catches the three leaked worker types. Full matrix is tracked in CI.

## Manual Review
- [x] Security review found no issues. General review identified an inactive mail fixture. Enabled memory mail and confirmed its worker appears in the negative control. Reviewed the shutdown order and the per-assembly and shared lifetimes.
