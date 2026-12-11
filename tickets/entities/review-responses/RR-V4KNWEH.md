---
id: RR-V4KNWEH
type: review-response
title: Reads race with replace plus collection
finding: ReadFamilyAttachment can fail with not-exist when a replace and a garbage collection run between its row read and its object read.
severity: minor
reason: Pre-existing on develop and transient\; a retry succeeds. Out of scope for the write-once key change.
status: deferred
---
