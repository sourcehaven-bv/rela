---
id: TKT-HTMV6G1
type: ticket
title: Split data-entry.yaml into shared and per-UI sections
kind: enhancement
priority: medium
effort: l
tags: needs-design
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Description

Phase 6, step 2 of DEC-QN21QLD (amendment of 2026-12-07). Two UIs (rela-deck
now, rela-sail later) will read one project, so `data-entry.yaml` splits into
shared meaning and per-UI presentation.

- rela owns lists, views, forms, actions and the sidebar, which both UIs read
through the API.
- Each UI owns a namespaced section (`deck:`, `sail:`) and registers its
validators through `uiconf.RegisterUIValidator`. A UI ignores the section of
another UI.
- A data migration moves the existing Deck-only keys (palette, quick entry,
apps, theme and similar) under `deck:`.

Needs a design pass: which keys are shared and which are Deck's, and how the
config editor (Configure) treats a section whose UI is not linked in.

Done when the in-tree projects load after the migration, and a config with an
unknown UI's section validates without errors.
