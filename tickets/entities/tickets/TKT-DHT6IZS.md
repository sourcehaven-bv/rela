---
id: TKT-DHT6IZS
type: ticket
title: 'Grouped list read: count and first N rows per group in one store query'
kind: enhancement
priority: high
effort: m
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

A kanban needs, per column and swimlane, the number of rows and the first N
rows. Today a client makes one list call per cell (4 for the ticket board, 24
for a 3 x 8 swimlane board). See RES-YX09WX4 (sdui spike, finding 1).

Add a grouped page read to the store and expose it on the list endpoint.

- `store.GraphGroupPage(ctx, q, GroupPage{By, PerGroup})`: per distinct value tuple of the `By` properties, the matched count and the first `PerGroup` rows in q's order.
- postgres and sqlite: one statement with `row_number()` and `count(*)` window functions partitioned by the group key.
- memstore and fsstore: a reference implementation in `graphquerynaive`; a differential test compares it with the SQL backends.
- `GET /api/v1/{type}?group_by=a,b&per_group=N` returns `meta.groups: [{key, total, ids}]` with the union of rows in `data`. Only on the pushdown path; a request that is not pushdown-eligible is refused with 400.

## ACL

Rows are gated (the principal's compiled read query) before they are counted or
cut, so a group total never counts a hidden entity. A `group_by` property hidden
from the principal on some visible row is refused, as a sort on it is, because a
card's group would disclose the value.

## Out of scope

Computed `group_by`, `columns_from`, `layout: wall`, SPA changes.
