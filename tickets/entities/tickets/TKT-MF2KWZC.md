---
id: TKT-MF2KWZC
type: ticket
title: Queue llm action proposals as changesets
kind: enhancement
priority: medium
effort: s
status: backlog
---

## Description

Add `apply: queue` to `llm:` actions: the action's proposal is stored as a
changeset for later review instead of being returned to the caller or applied.
Batch runs produce one changeset.
