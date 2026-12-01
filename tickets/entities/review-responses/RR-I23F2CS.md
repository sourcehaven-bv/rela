---
id: RR-I23F2CS
type: review-response
title: Stale old entity race
finding: Concurrent writes can sync edges against a stale before value
severity: minor
reason: Sync is idempotent and edges are ordinary relations; atomic commit is out of scope per plan
status: deferred
---
