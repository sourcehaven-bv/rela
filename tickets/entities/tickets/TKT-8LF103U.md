---
id: TKT-8LF103U
type: ticket
title: 'Correct per: entity related() face note in the schema guide'
kind: chore
priority: low
effort: xs
started: "2026-12-15"
completed: "2026-12-15"
status: done
---

## Description

The schema guide says a `related()` condition on a type read only on named faces
cannot be answered. It is refused only when the first relation is outgoing and
the reader reads the rule's own type only on named faces. Fixes #392.
