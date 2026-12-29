---
id: REV-CMRHOKM
type: review-checklist
title: 'Review: GraphCount total under a world with Any differs between naive and pgstore'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Automated Checks
- [x] Architecture lint and targeted world and differential tests passed on four backends. Verified the new assertion fails on the original code. Full build matrix belongs to the branch checks.

## Manual Review
- [x] General and security reviews approved the one-scan change. Verified the gated reader still returns matched for both counts and the raw caller uses AllFaces. No outstanding findings.
