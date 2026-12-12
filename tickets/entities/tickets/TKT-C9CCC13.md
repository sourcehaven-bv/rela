---
id: TKT-C9CCC13
type: ticket
title: 'Harden per: entity row picking'
kind: enhancement
priority: low
effort: s
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

Follow-ups from the BUG-8KDJRFP code review:

- The validator drops git-crypt locked rows before the row picker, while
`analysis` keeps them. A `per: entity` rule can judge a different face on the
CLI than on MCP or HTTP. Make the two agree.
- `store.EntityRows` keeps every row of an entity neither scope resolves. A
picker built from an empty `worlds.Compiled` would make every faced type
per-face again without a warning. Refuse such a picker when the schema has faced
types.
- Tests: a validator-level case for a faced type the default world does not
scope, an alias type, and a gated MCP `per: entity` case.

## Acceptance

- The three gaps above are closed and tested.
