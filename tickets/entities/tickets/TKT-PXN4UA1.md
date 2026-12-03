---
id: TKT-PXN4UA1
type: ticket
title: List rows carry per-field _versions
kind: enhancement
priority: medium
effort: s
status: backlog
---

## Description

List rows carry no `_versions`, so a board cannot send a field precondition for
the state the user saw. The gantt drag re-reads the entity at drag time, which
misses a change made between render and drag.

Add `_versions` (property tokens; content token only when the row carries
content; no relations token) to collection rows, computed from the wire
projection. No extra store reads. Clients echo the token in the existing
`preconditions`.
