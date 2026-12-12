---
id: TKT-1TVR82B
type: ticket
title: Transition and trigger related() refuse faced rows
kind: enhancement
priority: low
effort: s
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

A state-machine transition `when:` (`flowcfg/transitions` `bindTraversals` and
priming) and a trigger `when:` (`flowcfg/triggers` compile) refuse a row on a
named face when the condition uses `related(...)`. The transition is refused and
the trigger does not fire.

BUG-8KDJRFP and TKT-IASYDD4 lifted the same refusal for validation rules and ACL
grants: a condition follows identity-scoped relations only, so every face of an
id has the same answer. Check that the argument holds here and lift it.

## Acceptance

- A transition or trigger `when: related(...)` answers a faced row as it
answers the id, or the guide says why it cannot.
- Served `_transitions` and write enforcement agree.

## Also

The `acl.Request.GateTraversal` doc says an outgoing first hop reads the default
state's tail. The store reads identity edges with an empty tail, as the
TKT-IASYDD4 design review found. Correct that wording when this lands.
