---
id: TKT-A9QZ1SE
type: ticket
title: 'Search: counts per value of one property'
kind: enhancement
priority: high
effort: s
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

A dashboard query card's breakdown (hits of a search per value of one property)
has no API: a client must load every hit and count. Found while porting
data-entry to Halyard (FEAT-DRUYKUW).

Change: `GET /api/v1/_search?q=...&group_by=<property>` adds `meta.groups` (key,
total) and `meta.groups_partial`. A structured query over a stored string-shaped
property the principal reads on every row is counted in the store, one grouped
read per type. Other queries count in Go after one redaction: free text within
its relevance cap, others up to 20,000 hits (422 above).

## Acceptance criteria

1. Every hit counts, in list-card order (declared enum order for one type,
most hits first for several, no value last).
2. A value hidden by `visible:` counts in no group; `groups_partial` is true.
3. A structured count is one grouped read per type, scale-free on sqlite.
4. A Go-path count over 20,000 hits is 422.
