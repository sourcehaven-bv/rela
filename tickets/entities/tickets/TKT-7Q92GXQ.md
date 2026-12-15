---
id: TKT-7Q92GXQ
type: ticket
title: Correct the redactEntityFields godoc on clearing the body
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The godoc of `redactEntityFields` says the content is cleared when a collection
maps DESCRIPTION to the body and a property is hidden. The code clears it only
when a property named `body` is hidden. `visible:` names declared properties
only, and config validation refuses a property named `body` next to
`description: body` (GitHub issue 458).

## Acceptance criteria

1. The godoc and the test comment state when the content is cleared.
2. No other file gives the wrong statement.
