---
id: RR-QR9LUG3
type: review-response
title: Queued save repeats refused ops
finding: After a 422 a queued save of the same key diffs against the old base and may get a second 422.
severity: minor
reason: The queued save now goes through the same prune-and-retry, so it usually lands; a second message in a rare race is acceptable.
status: deferred
---
