---
id: TKT-JM663OU
type: ticket
title: Form sends rows edits as row ops
kind: enhancement
priority: medium
effort: m
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

The data-entry form saves a `type: rows` property by sending the whole list. Two
users who edit different rows of one entity overwrite each other, or the second
gets a field conflict. TKT-U0M2FS1 added row keys and row patch ops to the PATCH
API; the form does not use them yet.

Send a rows property's edits as row ops (`rows: {prop: [{op, key, before,
values}]}`), diffed by row key against the value the form loaded. Rows the user
adds get a key from the client. A 422 `invalid_row_op` (for example, a row
someone else removed) re-reads the entity and shows a clear message on the
field.

Also: the rows widget's shape check treats the reserved `key` cell as an unknown
field, so every keyed row shows as malformed.

## Acceptance criteria

- A rows edit in the form sends row ops, not the whole list, when every loaded row has a key.
- Two users editing different rows of one entity both keep their change (e2e).
- A 422 `invalid_row_op` re-reads the entity and shows a message on the field.
- Keyed rows render and edit normally.
