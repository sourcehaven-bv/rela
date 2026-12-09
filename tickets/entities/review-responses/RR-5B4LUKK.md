---
id: RR-5B4LUKK
type: review-response
title: Reuse depends on read committed
finding: Under repeatable read the reuse check could see a row deleted before the lock was granted.
severity: minor
resolution: The reuse query only returns a row when transaction_isolation is read committed\; otherwise the writer uploads a new key. Stated in the protocol comment.
status: addressed
---
