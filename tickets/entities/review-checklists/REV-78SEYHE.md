---
id: REV-78SEYHE
type: review-checklist
title: Retrospective review of BUG-P5QXDSU — First CLI command after a write rebuilds the whole search index (looks hung)
completed: "2026-12-20"
status: done
---

## Automated Checks

- [x] TestPersistentIndex_AdvancesWatermarkOnlyWhenCovered and stale marker tests passed.

## Manual Review

- [x] Reviewed #50. Covered writes advance the index watermark. Changing index format or losing the disk lock can still force a rebuild.
