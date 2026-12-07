---
id: RR-H3L4XFN
type: review-response
title: Missing tests for Tx view, cross-mode re-attach, skip path and real GC race
finding: 'Code review: risky paths had no tests; the GC race was only simulated by a hook.'
severity: significant
resolution: Added TestObjectStorageInsideTx, TestReattachSwitchesLocation, TestMoveToObjectsSkipsRowChangedDuringMove and TestBlobGCConcurrentWriters (fails 5/5 with the protocol disabled).
status: addressed
---
