---
id: PLAN-ZF06LN2
type: planning-checklist
title: 'Planning: Gate automation relation writes as the triggering principal (+ autocascade fatal-error contract)'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Understanding

- [x] Enforce relation create authorization for trigger writes.

## Approach

- [x] Authorize the normalized edge with the triggering principal and propagate denials.

## Risk Assessment

- [x] Earlier filesystem writes can persist on denial. Document this and the upgrade path.
