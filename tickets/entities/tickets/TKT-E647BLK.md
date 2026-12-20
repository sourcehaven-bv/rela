---
id: TKT-E647BLK
type: ticket
title: Range predicates on date properties in pushdown and derived indexes
kind: enhancement
priority: medium
effort: s
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

Push range predicates (`gte`/`lte`, and `gt`/`lt`) on date and datetime
properties to the store, and take them into derived-index specs. Part of the
smart-lists feature (RES-7SH71TW). Range filters such as Today and Upcoming need
them.

Date and datetime are already string-shaped (`metamodel.StringShaped`), so
`queryplan.listIndexSpec` accepts them for sort keys and `=` filters. The gap is
the operators: `listIndexSpec` takes only `=` filters, and `planListPushdown`
(`internal/dataentry/listpushdown.go`) pushes only `eq` and `ne`.

## Scope

- Push `gte`/`lte`/`gt`/`lt` on date properties in `planListPushdown`.
- Take range filters into `listIndexSpec`, with an index expression that matches
the comparison the store query uses, so the planner can use it.
- Cover both list indexes and per-control indexes.
- `storetest.RunGraphDifferential` cases for date ranges.

## Acceptance criteria

- A `gte`/`lte` date filter on a list page uses its derived index on postgres.
- Naive and SQL graph query paths agree on date-range results.

## Scope as implemented

- `planListPushdown` pushes `gt`/`gte`/`lt`/`lte` on a scalar `date` in the
default format with a calendar-day bound, as `store.OrderDate`.
- The Go filter path reads such a stored date through `store.CalendarDay`, as
the store does, so both paths keep the same rows. This changes the Go path for
stored values that are not a calendar day: a timestamp string in a date property
no longer matches a range (the `canonicalize_dates` migration rewrites those),
and an unquoted YAML date now does.
- Naive and SQL agreement on date ranges was already pinned by
`storetest` graphcond and `RunGraphDifferential`.
- A range on the leading sort key is an index condition on the existing list
index (pgstore EXPLAIN test).

Deferred to TKT-YQO6XOC: range filters as list index columns, and index use
under generic plans. Per-control indexes do not exist yet (TKT-2N9T4TQ).
