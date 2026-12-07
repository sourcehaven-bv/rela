---
id: TKT-4YF11NP
type: ticket
title: Live wakes for records, comments, piles and git
kind: enhancement
priority: high
effort: m
started: "2026-12-05"
completed: "2026-12-05"
status: done
---

## Description

Records, comments, piles and git status live outside the entity graph, so no
graph round replays their live subscriptions, and a server-built UI
(FEAT-DRUYKUW) shows stale grids, threads and piles. A first design woke a full
round for every such write, also for refused writes, which replays every
subscription of every user.

Change: the records, comments and piles services wake a topic after a successful
write only (`r:<type>`, `m:<entity id>`, `p:<owner>`, `p:*` for entity renames
and deletes); a git sync wakes `g`. The live worker runs a topic round over the
route subscriptions whose topic was woken. Record and comment topics come from
the subscription path; a pile subscription learns its owner topic from its own
replay, as channel subscriptions do. The hubs are in-process; woken route
subscriptions take part in the safety turns, so a write on another node reaches
them within the safety period (about 14 s). Route shapes added:
`_records/{type}` with `_aggregate`, `_batch`, `_transaction`;
`_comments/{type}/{id}`; `_piles`, `_piles/{id}`; `_git/status`. An aggregate
without an owner counts against the diagram caps.

## Acceptance criteria

1. A successful write frames the subscriptions it can move and no other: a
comment frames its entity's thread for readers, a pile write its owner's piles,
a record write its type's routes.
2. A refused write wakes nothing.
3. Woken route subscriptions take safety turns.
4. Routes parse with their keys; others are 400.
