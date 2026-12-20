---
id: TKT-6IFUUU
type: ticket
title: Filter lists on latest_by roll-up values
kind: enhancement
priority: low
effort: l
status: wont-fix
---

## Description

Follow-up of TKT-6I2OPG. A list filter on a `latest_by` roll-up (for example
`laatste_testresultaat == gefaald`) is refused today. Pushing it down needs a
lateral/ranked subquery per backend that keeps the reader's gate and field
visibility.

## Closed as wont-fix

Done by TKT-N7P2RUP. `withQueriedRollups` (`internal/httpapi/rollups.go`)
computes `latest_by` roll-ups before filtering, so URL filters on them work. A
Postgres pushdown is a speed change with no measured need. Status is wont-fix,
not done, because this ticket has no review checklist.
