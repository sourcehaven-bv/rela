---
id: TKT-65XPRD8
type: ticket
title: Several-types read takes types and an id set instead of a list
kind: refactor
priority: medium
effort: s
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

The read behind `GET /api/v1/_lists/{id}/rows` for a list with several
`entity_types` takes a `dataentryconfig.List`. Named queries over several types
need the same merged read, but they have no list.

This refactor changes the input of that read (`multiTypeListPage`) and no HTTP
answer:

- It takes the row types, the shared request values and a function that adds
the values of one type. Lists pass a function that sets `list_id`.
- It takes an optional set of ids that narrows the rows of every type. It uses
the existing `gatedListQuery.reach`. No production caller sets it yet; the
several-types query read will, for its anchor.

Out of scope: a new endpoint, config key or exported API.

## Threat note

Asset: rows and their existence behind the ACL. Actor: a signed-in reader.

| Threat | Mitigation | Test |
| --- | --- | --- |
| The id set adds rows the reader may not see, or rows of another type. | The ids only limit the gated read of each type. They are never a source of rows. | `TestMultiTypeList_NarrowedByIDs` |
| The total counts a related row that is hidden. | The total is the sum of the gated totals per type, after narrowing. | same test, with a type and a row hidden by the ACL |
| The store answers the page itself and skips the narrowing, so rows outside the set are served. | The pushdown declines when an id set is present. | same test; every case can be pushed down without the set |
| An empty id set reads as "not narrowed". | Nil means not narrowed; an empty set gives no rows. | same test |
| The refactor drops the gate or condition of one type. | Each type still runs the single-type pipeline unchanged. | existing `TestMultiTypeList_*`, unchanged |
