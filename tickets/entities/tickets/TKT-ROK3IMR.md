---
id: TKT-ROK3IMR
type: ticket
title: Incoming relation fields in view properties sections
kind: enhancement
priority: medium
effort: m
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

Let a relation field in a view `properties` section show the edges that end at
the entry, with `direction: incoming`. Today such a field shows outgoing edges
only, so a task cannot show its owner when the relation runs from person to
task.

- `direction` is `outgoing` (default) or `incoming` and needs `relation`. An incoming relation must end at the entry type, and `style_from` is checked on the source types.
- Sources the reader may not read are left out.
- The field carries `creatable` and `removable` on the wire, decided by the same checks as the write, `relation_grants` included. Both are always present and are false when the server cannot decide.
- Writes use the existing PATCH with the inverse name.
