---
id: TKT-LT8Q3M6
type: ticket
title: Quick capture with several targets and a signed-in owner
kind: enhancement
status: done
completed: "2026-12-24"
---

## Description

Track quick capture from #520 across rela and rela-deck. A project may need
several capture targets with an owner relation chosen from the signed-in user.

## Acceptance

- List and page assign resolve `$user` to a readable user entity through the
request identity. Omit an unavailable user without clearing a relation. Preserve
normal row and relation write checks.
- Support the same default on relation fields in create forms.
- In Deck, add permission-aware creation, navigation and actions to the
palette. Accept several quick entry targets and retain single-form config. Use
the first target for text without a prefix.
- Verify the browser and desktop shortcuts, no-user case and restricted roles.

- The guide describes the form default and the quick entry targets.

## Delivered

- `$user` in list and page assigns: the assign change.
- The relation default in create forms: TKT-EQ25XCT, GitHub sourcehaven-bv/rela#682.
- The palette and the quick entry targets: TKT-912LF9 in rela-deck.
- The guide: this change. It describes both keys.

Not checked: the popup in a real desktop build.
