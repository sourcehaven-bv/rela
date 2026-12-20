---
id: REV-J0AW2ZX
type: review-checklist
title: 'Review: Arch lint: ban raw os.*/io I/O in high-level components'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] Run architecture tests and verify the ticket workflow.

## Manual Review

- [x] Reviewed the existing exceptions in 22 files. The check covers host paths while allowing HTTP and injected streams. Existing exceptions are pinned by count.
