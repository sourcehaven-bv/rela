---
id: RR-RQBXNH1
type: review-response
title: Delete landing after a timed-out request
finding: A delete request that times out may still be carried out by S3 after the rollback released the locks.
severity: minor
reason: Present before this ticket with single deletes; batching widens it from one key to at most 100. Closing it needs a repair pass that finds rows naming missing objects, which is a separate feature (TKT-3I0KHYU).
status: deferred
---
