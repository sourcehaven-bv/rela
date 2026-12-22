---
id: TKT-HRNROME
type: ticket
title: Change list says when the text of an entity changed
kind: enhancement
priority: medium
effort: s
started: "2026-12-22"
completed: "2026-12-22"
status: done
---

An update that changes the body of an entity is recorded as `updated`, the same
as a save without changes. An update that changes the body and some properties
names only the properties.

- The audit summary names the body change: `updated; content` or `updated: status; content`.
- `GET /api/v1/_changes` reports it as `content_changed: true`. The `summary` on that wire keeps its form.
- The properties a save hook changed are listed and judged like those of the caller.
- The names are read as the schema allows them, and a name that is not stored whole is left out.
- Old records keep their meaning.
