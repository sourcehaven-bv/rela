---
id: TKT-0KD2KP5
type: ticket
title: Kanban relation-column moves send a relations precondition
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

On a kanban board whose columns come from a relation (`columns_from`), a card
move replaces the card's edge with no precondition. If another user re-pointed
the edge after the board loaded, the move overwrites their change without a
conflict.

List rows carry no relations token: a row's edges are not the set a PATCH
checks. So the move reads the entity first, as the gantt drag does. It refuses
the move when the stored target differs from the column the board showed, and
sends the GET's relations token as `preconditions.relations` to guard the gap
between that read and the write. A conflict shows the existing "changed
elsewhere" message.
