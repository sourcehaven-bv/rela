---
id: RR-K3AVLVY
type: review-response
title: Store union is the wrong layer
finding: A UNION ALL with an outer sort loses per-type index top-N on postgres and drops whole unions to the naive path on sqlite when one part is inexact. Pushdown is all-or-nothing per type so mixed lowering was undefined.
severity: significant
resolution: Dropped PR 1. Each type runs the existing pipeline (pushdown or Go path) with limit offset+limit; httpapi merges with the Go sort comparator and sums per-type counts. No store changes.
status: addressed
---
