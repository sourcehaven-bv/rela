---
id: TKT-JOD7Y24
type: ticket
title: List rows carry per-field _versions
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

List rows carry no `_versions`, so a board cannot send a field precondition for
the state the user saw. The gantt drag re-reads the entity at drag time, which
misses a change made between render and drag.

Add `_versions` to collection rows, computed from the wire projection: property
tokens, a content token only when the row carries content, no relations token.
No extra store reads. Clients echo a token in the existing `preconditions`; a
mismatch is the existing 412.

The kanban sends the row token of each moved property on a column or lane move.
The gantt keeps its own guard: it compares the stored date with the one it
showed before it writes.
