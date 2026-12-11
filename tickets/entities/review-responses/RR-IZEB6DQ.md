---
id: RR-IZEB6DQ
type: review-response
title: New route parameter set is undefined
finding: handleV1ListEntities threads one type through include/link context/busy/comment_counts/group_by/manual order/page scope/actions/headers.
severity: significant
resolution: 'Explicit allowlist: filter on shared properties, sort, q, page, per_page, world. Every other parameter is 400. Rows serialize with their own plural; Link headers use the list path.'
status: addressed
---
