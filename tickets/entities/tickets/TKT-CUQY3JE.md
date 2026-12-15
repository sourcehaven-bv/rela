---
id: TKT-CUQY3JE
type: ticket
title: Pile keeps one item per entity and content state in the flows guide
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The flows guide says a pile keeps one item per entity. The pile stores one item
per entity reference, which is the id plus the content state, so an entity with
content states can have several items. `about: target` pushes every stored state
of the target (GitHub issue 395). The sentence in the `notify` output list and
the growth reasoning for `commented` rules now say "per entity and content
state".

## Acceptance criteria

1. No guide sentence says a pile keeps one item per entity without the content state.
2. `docs/flows.md` is regenerated from the guide.
