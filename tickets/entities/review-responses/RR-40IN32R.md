---
id: RR-40IN32R
type: review-response
title: Single-ref count wrapper duplicated
finding: Five copies of the same wrapper.
severity: minor
resolution: store.OutgoingCountsOf used by every wrapper.
status: addressed
---

**Finding:** Five copies of the same wrapper.
