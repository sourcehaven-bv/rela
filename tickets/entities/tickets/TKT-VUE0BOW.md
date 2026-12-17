---
id: TKT-VUE0BOW
type: ticket
title: 'spaces[].after_create: stay on the page after a create'
kind: enhancement
priority: medium
effort: xs
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

A space's Create menu opens the create dialog and, after a save, the new
entity's page. rela-deck TKT-OXH83V lets a space keep the user on the current
page instead. This ticket adds the config key and the wire field:

- `spaces[].after_create: open | stay` (default `open`), validated by an
allowlist.
- `/_sidebar` carries `"after_create": "stay"` for the current space when it
sets `stay`, and nothing otherwise.
- The Configure allowlist and `docs/data-entry.md`.

## Threat model

- The value comes from app.yaml (the owner or the Configure editor) and is checked against two allowed values; an unknown value fails the load.
- It changes only where the UI goes after a create the server already authorized; it grants nothing and is the same for every principal of the space.
