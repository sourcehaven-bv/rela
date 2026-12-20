---
id: TKT-NIJ7YF5
type: ticket
title: hide_empty_fields on an entry properties section
kind: enhancement
priority: medium
effort: s
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

Server half of rela-deck TKT-80JY31. A `display: properties` section on `source:
entry` gets `hide_empty_fields: true`. The entity page then leaves out fields
without a value and offers a toggle to show them. The filtering is in the SPA,
so the toggle needs no second request; rela only loads, validates and serves the
key.

- `ViewSection.HideEmptyFields` (`hide_empty_fields`).
- Config load refuses it unless `display: properties` and `source: entry`, and
in a form side panel.
- `v1.ViewSection.Hide` includes `empty_fields` (`v1.SectionHideEmptyFields`) when enabled.
- Docs: `docs/data-entry.md`, `docs/data-entry/api-reference.md`.

## Threat model

- Input is the operator's `app.yaml`, a bool on an allowlisted display and
source. Presentation only; no change to gating or redaction.
- The SPA treats a `visible:`-redacted field as empty, using `_redacted`, which
the API already serves. The hide decision never depends on a hidden value.
