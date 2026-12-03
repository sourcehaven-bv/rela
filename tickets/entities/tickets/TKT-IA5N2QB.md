---
id: TKT-IA5N2QB
type: ticket
title: Select a named view on _views with ?view=
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

`GET /api/v1/_views/{type}/{id}` always runs the type's configured view, or a
synthesized default. A server-driven UI client needs to name the view it
renders: `?view=<name>` selects a configured view by its key in `views:`.

## Acceptance criteria

- Without `view`, behaviour is unchanged.
- `?view=<name>` runs that view; the entry is row-gated exactly like the default path.
- An unknown view name is a 404 `view_not_found` naming the view (config is not secret).
- A view whose `entry.type` is another type is a 400 `view_type_mismatch`.
- A repeated or empty `view` parameter is a 400.
- The view checks run before the entry gate, so they disclose nothing about entity existence.
