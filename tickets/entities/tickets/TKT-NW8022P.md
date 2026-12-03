---
id: TKT-NW8022P
type: ticket
title: Per-row allowed transitions on list rows
kind: enhancement
priority: medium
effort: s
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

List rows carry `_actions.update` but not which values the principal may set on
a state-machine field. A board lets a card move to any column, and the server
refuses only after the drop.

Add per-row `_transitions` (same shape as single-entity GET) to list responses,
opt-in via `?include=transitions`. Compute it with the existing
`TransitionVerdicts`, so list, GET and the write path share `decideMove`.

Cost: edges and plain `when:` run in memory; guards use the per-page primed
local roles. Transition `when:` programs with `related(...)` are primed once per
page (one store query per distinct traversal and type), so a list page does no
per-row lookups. Pin with a `storetest.Counting` budget test.

No user Lua on the read path: `when:` is the predicate engine.
