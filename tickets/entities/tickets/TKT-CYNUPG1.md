---
id: TKT-CYNUPG1
type: ticket
title: 'Halyard UI S3: kanban board lens'
kind: enhancement
priority: high
effort: l
started: "2026-12-03"
completed: "2026-12-03"
status: done
---

## Description

Map rela kanbans onto the Halyard board@1 lens in
internal/halyardui/pages/kanban.go, at parity with the SPA kanban: lanes from
columns and columns_from, swimlanes, wall layout, card fields and tones, lane
counts and more, drop rules from _transitions, version preconditions on moves,
create in a lane, live updates through grouped delta subscriptions.

Stacked on S1 (TKT-RZFRO6B).
