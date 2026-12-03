---
id: TKT-DCTN93X
type: ticket
title: 'Live views: replay only subscriptions that read a changed type'
kind: enhancement
priority: medium
effort: m
status: backlog
---

## Description

Every entity change replays every live subscription (`internal/httpapi/live.go`,
`collect`). Presence, channel, inbox and busy rounds are already narrowed to
what changed, entity rounds are not. Editing a risk replays a board that lists
only tickets.

Record, per replay, the entity types it read: the listed type plus the types
reached through `related(...)` filters, rollups, role relations and includes. A
changed round then replays only subscriptions whose types overlap the changed
types. A subscription whose read set is unknown is always replayed, so a missing
type can only cost a replay, never a missed frame. A policy reload still replays
everything.
