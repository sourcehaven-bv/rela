---
id: TKT-IHCN13V
type: ticket
title: Group the fields of the widest API wire types
kind: refactor
priority: low
effort: s
started: "2026-12-24"
completed: "2026-12-24"
status: done
---

## Description

Four wire types in `pkg/apiwire/v1` were over the plimsoll limit of 20 exported
fields and carried a directive. Part of TKT-N0IKN9.

Their fields are now grouped by meaning in embedded structs:

- `Entity`: `EntityData` and `EntityAlternatives`
- `Config`: `ConfigViews` and `ConfigNavigation`
- `ViewSection`: `SectionContent`
- `Message`: `MessageThread` and `MessageOffers`

Each group holds fields that were next to each other, so the JSON keys, their
order and their `omitempty` behavior stay the same. `TestGroupedWireKeys` pins
the keys of the four types.
