---
id: RR-2XBF2MN
type: review-response
title: Pick the reused row deterministically
finding: Reuse should prefer an existing object and pick one row deterministically.
severity: minor
resolution: The reuse query orders by seq descending and checks the object's size before reuse.
status: addressed
---
