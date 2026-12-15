---
id: TKT-NO593BC
type: ticket
title: Correct the create-response statement on _fields._content in the API reference
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The data-entry API reference says create responses never carry
`_fields._content`. The `201` response of a create or clone does carry it,
because it is rendered like any entity and describes the new row as an update
would judge it. Only the `?dry_run=true` response omits it (GitHub issue 339).

## Acceptance criteria

1. The paragraph says the dry-run omits the key and the `201` response of a create or clone carries it.
2. No other file gives the wrong statement.
