---
id: TKT-4BP15MV
type: ticket
title: 'Grouped reads: per-group summaries and relation keys'
kind: enhancement
priority: high
effort: m
started: "2026-12-04"
completed: "2026-12-04"
status: done
---

## Description

A kanban board's `column_summary:` (count, sum, avg, min, max per column) and a
`columns_from` board (columns from a single-valued relation) cannot be served by
the grouped list read: it groups only by stored scalar properties and returns
only counts. A UI must then load every card to compute the summaries itself, or
cannot draw the board at all. Found while porting data-entry to Halyard
(FEAT-DRUYKUW).

Change, on `GET /api/v1/{plural}?group_by=...`:

- `summary=count,sum:amount,...` adds per-group `summaries`. The functions
and property types are those of `column_summary:`. Values hidden by `visible:`
are folded out after redaction and the summary says `partial`.
- `group_by=<relation>` groups by a relation that starts at the type and
declares `max_outgoing: 1`. The key is the target id when the principal reads
the target, null otherwise.

`count` is answered from the store's group totals and keeps the pushed-down
grouped read. Other summaries and a relation key take the list Go path, which is
existing request-path debt (`listPipeline.scanType`, TKT-5SXPBL1).

## Acceptance criteria

1. Summaries fold every row of a group, not only the listed ones.
2. A value hidden by `visible:` is left out and marks the summary partial.
3. Invalid summaries (bad function, wrong type, list property, count with a
property, summary without group_by, more than 8, repeats) are 400; a fold
over more than 20,000 rows is 422.
4. A relation key groups by the served target; an unreadable target gives a
null key; many-valued or mixed relation keys are 400.
5. `summary=count` costs one grouped read, scale-free on sqlite.
