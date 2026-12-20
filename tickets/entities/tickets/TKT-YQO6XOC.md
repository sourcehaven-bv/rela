---
id: TKT-YQO6XOC
type: ticket
title: List indexes under generic plans, and range filters in list index specs
kind: enhancement
priority: medium
effort: m
status: backlog
description: Literal property names where a derived list index must match under generic plans, and range filters as trailing list index columns.
---

## Description

Found in the TKT-E647BLK design review.

1. pgstore binds a property name as a parameter: `(e.properties ->> $n)` in
`propCondOn` and in unranked order keys (`orderKeySQL`). A one-shot EXPLAIN
substitutes the value and matches the derived list index on
`(properties->>'due')`. Under a cached generic plan, which pgx can reach through
prepared statements, the expression no longer matches the index, and the page
falls back to a scan and a sort. Render the quoted property name as a literal
where a derived index must match (as ranked keys already do), and pin it with an
EXPLAIN under `plan_cache_mode = force_generic_plan`.
2. `queryplan.listIndexSpec` skips range filters in `list.Filters`. A
selective range on a property that is not the leading sort key then runs as a
per-row filter on every fetched row. Add the range properties as trailing
columns after the order keys, so postgres checks them in the index. This needs
item 1 to hold under generic plans.

Per-control indexes for smart lists stay with TKT-2N9T4TQ.
3. Push instant bounds on a date range (`filter[due][lt]=$now`, a datetime
bound) with the rule `queryplan.lowerDate` applies to conditions. These take the
Go path today, which is correct but scans the type.
4. Equality filters (`eq`, `ne`, `in`) on a default-format date compare the
stored text on both paths, so an unquoted YAML date (fs) matches a range but not
`filter[due]=<day>`. Decide whether equality should read the day with
`store.CalendarDay` too.
