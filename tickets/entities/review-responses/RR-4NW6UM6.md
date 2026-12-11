---
id: RR-4NW6UM6
type: review-response
title: An unsorted list never pushes down to the store
finding: Injecting sort=id per type made planListPushdown refuse the plan, so every unsorted page scanned each member type in Go. sort=, also skipped the id order.
severity: significant
resolution: planListPushdown drops a trailing ascending id sort, which is the store order's own tiebreak. The no-sort check uses parseSortParam. The budget test now runs unsorted too and passes the rows check.
status: addressed
---
