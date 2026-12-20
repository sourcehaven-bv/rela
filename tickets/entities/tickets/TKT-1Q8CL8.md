---
id: TKT-1Q8CL8
type: ticket
title: Sort lists by a roll-up
kind: enhancement
priority: low
effort: l
status: wont-fix
---

## Description

Follow-up of TKT-6I2OPG. `sort=` on a roll-up property is a 400 today. Sorting
needs the aggregate in the paged list statement on every backend, computed with
the reader's gate.

## Closed as wont-fix

Done by TKT-N7P2RUP. Lists sort and filter on roll-ups by computing them for
every row in scope before paging (`withQueriedRollups` in
`internal/httpapi/rollups.go`). Only `body_tasks` and `rows` roll-ups are
refused. Moving the sort into the paged SQL statement is a speed change with no
measured need. Status is wont-fix, not done, because this ticket has no review
checklist.
