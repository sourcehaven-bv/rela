---
id: RR-2L5CV70
type: review-response
title: A check under the changeset lock can exhaust the connections
finding: It needs a second connection while others wait for the row.
severity: significant
resolution: The check runs just before the erasure, without the lock.
status: addressed
---
