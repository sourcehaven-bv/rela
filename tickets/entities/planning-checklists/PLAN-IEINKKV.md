---
id: PLAN-IEINKKV
type: planning-checklist
title: 'Planning: Check workflow readiness in offline project diagnostics'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Doctor misses expression and workflow errors that block startup.
## Approach
- [x] Reuse schema compilers with an offline traversal binder. Read workflow bytes once and validate triggers, hooks, flows and app references.
## Risk Assessment
- [x] Do not open the project store or run actions. Preserve skipped prerequisites and JSON output. Check valid and invalid fixtures.
