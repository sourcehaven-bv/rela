---
id: TKT-0HLG9H
type: ticket
title: count_related() predicate lowered into store queries
kind: enhancement
priority: low
effort: l
status: wont-fix
---

## Description

Follow-up of TKT-6I2OPG (read-time roll-ups). Add a `count_related(path, where)`
predicate function so filters and conditions can compare a related count,
lowered into `store.GraphQuery` the way `related(...)` is, so lists can filter
on it without a per-row fold.

## Closed as wont-fix

Superseded by TKT-L4E6JWC. A `count` roll-up with `where:` can be read from a
list `condition:` or a URL filter, which meets the need to filter on a related
count. A separate `count_related()` function is not needed. If Postgres speed
becomes a problem, a pushdown ticket for count roll-ups replaces this one.
