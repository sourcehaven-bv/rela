---
id: TKT-K03QEKK
type: ticket
title: Relation POST answers warnings and version tokens
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

`POST /api/v1/<plural>/<id>/relations/<type>` answers an empty 201. A
server-driven client (relation pickers, slice G3 of the SDUI parity work) cannot
tell which meta it sent was not declared or mistyped, and has no token to send
as a precondition on its next write.

Answer the 201 with a JSON body:

- `from`, `type`, `to`, `meta` (the caller's redacted view), as the
relation PATCH answers.
- `warnings`: the soft meta conditions (`unknown_meta_key`,
`meta_type_mismatch`) in the existing `{code, path, detail, direction}` shape,
paths `/meta/<key>`.
- `relations_version`: the path entity's new `_versions.relations` token,
which a following PATCH can send in `preconditions.relations`.
- `ETag` header: the edge ETag a GET of the edge serves, for If-Match on
the relation PATCH/DELETE.

Existing clients ignored the empty body, so a body is additive.
