---
id: PLAN-CYPE5HV
type: planning-checklist
title: 'Planning: Enforce PostgreSQL query budgets for every analysis stage'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Bound each analysis stage and the cold endpoint on both small graphs and a paged graph.
## Approach
- [x] Use the existing field-gated PostgreSQL fixture and SQL counter. Pin issue counts and the six stages plus both rules so a skipped stage cannot improve the budget.
## Risk Assessment
- [x] Use a disposable database with schema isolation. Assert statement ceilings and avoid wall clock gates. Keep PostgreSQL tests in the existing wiring CI job.
