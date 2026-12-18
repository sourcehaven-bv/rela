---
id: RR-9L2MMPQ
type: review-response
title: Prune batches must take the version lock
finding: Purge, sweep and tag writes serialize on withVersionLock; tags use ON DELETE RESTRICT so a racing tag aborts a batch.
severity: significant
resolution: Each batch runs in a short transaction under withVersionLock.
status: addressed
---
