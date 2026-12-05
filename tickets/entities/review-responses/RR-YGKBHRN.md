---
id: RR-YGKBHRN
type: review-response
title: Postgres cost of the OR branch query
finding: A global face-scoped reader now gets face = ANY OR EXISTS(edge) when a conferring relation adds a face. Nothing pins the cost.
severity: minor
reason: One query per list read and not per row. It only applies when a conferred role adds a face the global role lacks; before the fix those principals were wrongly denied. A cost budget needs a postgres EXPLAIN harness that does not exist for read-gate queries; worth its own ticket.
status: deferred
---
