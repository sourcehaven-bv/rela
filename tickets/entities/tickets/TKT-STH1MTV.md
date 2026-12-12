---
id: TKT-STH1MTV
type: ticket
title: Fixed notice on entity types and header on pages
kind: enhancement
priority: medium
effort: m
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

An operator can only show fixed text above lists, kanbans, calendars and gantts
(`header:`). There is no way to put a notice on every entity of a type, such as
"this type is deprecated; use X instead", or a header on a page. A validation
rule that always fails is the only workaround, and it misuses validation for a
notice.

## Design

- `notice:` on an entity type in `schema.yaml`. Plain text, one line, at most
500 characters, no invisible or control characters (`texthazard`). Checked at
schema load. A variant inherits it from its abstract type and may override it.
- Served as `notice` on the entity type of `/api/v1/_schema` and
`/api/v1/_schema/types/{name}`, and in the MCP `schema` tool (type list and type
detail), so agents see it before they create an entity.
- `header:` on a page in `data-entry.yaml` (`PageHeader`): markdown, like a
list `header:`. Served in `/_config` pages and the sidebar payload.
- Clients render it: the detail page shows the type notice in its banner
before the face notes, and on the create and edit forms; a page shows its
`header:`. That work is in rela-deck and rela-sail.
- No `when:` condition. Faces cover the per-entity case.
- No `deprecated:` flag: the notice describes; `acl.yaml` stops creation.

## Acceptance

- Schema load accepts a valid notice and refuses one with a line break,
control character or more than 500 characters.
- `/_schema` and the MCP schema tool carry the notice; a type without one
omits the key.
- A page `header:` appears in `/_config` and the sidebar payload.
- docs-project documents both keys.
