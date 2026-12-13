---
id: RR-633QWSB
type: review-response
title: Missing store error and nil-relation cases
finding: outgoingcounts_test lacked these cases.
severity: nit
resolution: TestOutgoingCounts_StoreErrorReturned covers batch; TestOutgoingCounts_NilRelationSkipped added.
status: addressed
---

**Finding:** outgoingcounts_test lacked these cases.
