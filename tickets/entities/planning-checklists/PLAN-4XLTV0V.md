---
id: PLAN-4XLTV0V
type: planning-checklist
title: 'Planning: Compare graph reads after seeded cross-backend mutation sequences'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Compare graph results at each state transition instead of relying on a single static dataset.
## Approach
- [x] Generate deterministic operations with forced coverage of linked and unlinked entities, reinsertions and sorting ties.
## Risk Assessment
- [x] Use backend fixtures and a disposable Postgres test schema. Report seed and step on failure.
