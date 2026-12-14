---
id: TKT-DWE6MJO
type: ticket
title: Named queries in app.yaml for downstream UIs
kind: enhancement
priority: high
effort: l
started: "2026-12-13"
completed: "2026-12-13"
status: done
---

## Description

A web UI can only read what a list or board in the config selects, and each UI
repeats those rules in its own way. rela-sail needs to name a selection once and
read the same rows everywhere.

Add `queries:` to the app config: named selections that rela applies on the list
read (`GET /api/v1/{plural}?query_id=<name>`).

The config file now serves several UIs, so it is renamed from `data-entry.yaml`
to `app.yaml`, and `RELA_DATAENTRY_USER` to `RELA_DEV_USER`.

## Design

- `query_id` expands into an ordinary list read: the query's condition, static
filters, query scope and sort. ACL, the field gate and redaction then apply as
for any list read.
- A query declares its request parameters (`params:`), group-by properties
(`facets:`) and relations it can be narrowed by (`anchors:`). Any other
parameter is refused.
- `pkg/uihost/uiconf` exports the query types, so rela-sail can validate its
own config against them.
- A project that has only `data-entry.yaml` is refused with the rename to make.

## Threat model

The rows a query selects are presentation, not access control. Anyone who may
read the type can also read it without `query_id`.

| Threat | Measure |
| --- | --- |
| A query read returns rows or values the reader may not see | It runs through the ordinary list read, with the same ACL, field gate and redaction |
| A reader widens a selection with an undeclared parameter | Undeclared parameters give 400 |
| `via` and `context` reveal that a hidden entity exists | The context is read through the page anchor's gated read; hidden and missing both give the same 404 |
| A condition that did not compile lets every row through | The read fails |
| An un-renamed config reads as "no config" and drops rules silently | Loading is refused with the rename to make |

Trust boundary: the config comes from the operator; every request parameter is
untrusted. No new write path, no new stored data and no new personal data.

## Acceptance

- A query read returns the rows of the equivalent list read, under an ACL.
- An undeclared parameter gives 400; an unknown query or one of another type 404.
- A hidden and a missing context give the same 404.
- A query that names something the schema does not have fails at load.
- A project with only `data-entry.yaml` is refused with a message naming both files.
- The data entry guide describes the section.
