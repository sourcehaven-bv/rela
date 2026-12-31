---
id: PLAN-8GYWLSR
type: planning-checklist
title: 'Planning: Trace typed conditions and report field impact across configuration'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Direct scalar references miss conditions and make it expensive to scan a whole entity type.
## Approach
- [x] Build a per-type index of direct fields and typed predicates. Expose one-property references and type-level impact and unused candidates with deterministic positions.
## Risk Assessment
- [x] Mark unsupported expressions unknown. Exclude scripts explicitly. No auto-deletion. Preserve aliases and ambiguous source handling.
