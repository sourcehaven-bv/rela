---
id: TKT-LT8Q3M6
type: ticket
title: Quick capture with several targets and a signed-in owner
kind: enhancement
status: backlog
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

The assign change covers the first item. TKT-EQ25XCT covers the server part of
the second. The rest remains open.
