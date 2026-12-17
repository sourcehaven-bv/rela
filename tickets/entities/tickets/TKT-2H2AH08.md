---
id: TKT-2H2AH08
type: ticket
title: List group colours accept shades and palette colours
kind: enhancement
priority: medium
effort: s
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

A list group's `color` (`group_by.groups[].color`) accepts only bare hue names
(`ParseNamedColor`). `styles:` and the dashboard matrix accept a kit shade
(`red/700`) and a name from `palette.colors` (`ParseColor`). Accept the same
three forms for a list group, so a group heading dot can match a design system.

## Approach

- Validate a group colour with `ParseColor(color, cfg.OperatorColors())`, for
value groups and computed groups.
- Add `Class` (`yaml:"-"`, `json:"class,omitempty"`) to `ListGroup`. The schema
handler fills it with `Color.StyleClass()` when it serves lists, as
`ResolveKanbanCellClasses` does for kanban cells. `color` stays on the wire
unchanged, so an older SPA keeps working for bare hues.
- Update the colour-name docs in `docs/data-entry.md`.

The SPA side (paint the dot from `class`) is a rela-deck ticket.

## Acceptance

- `red/700`, `brand` (defined under `palette.colors`) and `red` validate; the
served group carries `kit-red-700`, `custom-brand` and `badge-red`.
- An unknown name, an unknown shade and an undefined operator name fail the
config with an error naming the group.
