---
id: TKT-EEPNKCM
type: ticket
title: 'Entity page tabs: scope rows along a relation path or recursively'
kind: enhancement
priority: medium
effort: m
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

A `list:` or `kanban:` tab on an entity page (and a card of an entity dashboard)
narrows its rows with `scope: {relation, direction}`. That reaches only the rows
one relation away from the anchor. An initiative page cannot show the tasks of
every project under it, and a task page cannot show all of its subtasks at every
level.

Add a walk form of the scope:

```yaml
scope:
  along: [contains, has-task, subtask*]
  max_depth: 10
```

`along:` lists relation segments in the syntax of an `along:` roll-up: a
relation name walks from → to, a declared inverse name walks to → from, and a
`*` suffix repeats the segment zero or more times. The rows are every entity of
the tab's type the walk visits. Rows keep the list's filters, sort, grouping,
condition and ACL.

## Acceptance criteria

- `scope: {along, max_depth}` loads on a list or kanban tab of an entity page
and on an entity dashboard card; a path that cannot reach the row type, an
unknown or content-scoped or symmetric relation, a repeat without `max_depth`,
or a depth outside 1..32 fails to load.
- The walk runs in the store as one statement on postgres and sqlite
(`store.AlongWalk`), gated per hop by the reader's read query: a hidden
intermediate entity hides its descendants, and they do not count.
- Cycles terminate; the walk stops at `max_depth`.
- A walk over the row or hop cap answers 422 `read_too_large`, never a
truncated list.
- Budget test: store calls are the same at 10 and 50 rows and do not grow with
the store.
- Docs describe the form.
