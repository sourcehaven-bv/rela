---
id: TKT-SWN8FZO
type: ticket
title: Bound webhook sanitiser table cells per body
kind: chore
priority: medium
effort: xs
started: "2026-12-02"
completed: "2026-12-02"
status: done
---

## Description

Issue #140 (CISO review of #108): `MaxSanitizeCells` bounded table cells per
block, not per body. About 90 small tables in 32 KiB took 2.75 s, while the
threat model on TKT-P0EPGPK claimed about 0.2 s per delivery.

## Approach

Count table cells across the whole body. A block that would take the sum over
4096 is escaped. Correct the threat model figure and docs/webhooks.md.

## Acceptance

- Many small tables in a 32 KiB body sanitise in well under 1 s (measured about 30 ms).
- A test pins that the budget is shared across blocks.
