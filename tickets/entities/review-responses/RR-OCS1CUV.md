---
id: RR-OCS1CUV
type: review-response
title: Non-canonical date strings reach the database backends
finding: ParseDateValue accepts RFC3339 with offsets on a date property, and legacy rows can hold TBD; byte order disagrees with Go instants and Nil binding.
severity: critical
resolution: 'TKT-4Z2BIRG: OrderDate only reads real YYYY-MM-DD days (TBD, 2026-02-30 match nothing, as Go binds them nil); writes store the UTC day; the canonicalize_dates migration step rewrites legacy RFC 3339 values. Pinned by storetest GraphCond/OrderDate and the graph differential on every backend.'
reason: 'Not reachable in this ticket: no date comparison is pushed to postgres or sqlite, so a non-canonical stored string is judged in Go after the read. Canonicalizing stored dates is a precondition of exact lowering, tracked in TKT-4Z2BIRG.'
status: addressed
---
