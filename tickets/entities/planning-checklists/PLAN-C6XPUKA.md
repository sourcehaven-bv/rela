---
id: PLAN-C6XPUKA
type: planning-checklist
title: 'Planning: Check graph query parity after mixed mutations'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Detect stale graph query results following entity and relation writes across SQLite and PostgreSQL.
## Approach
- [x] Replay a fixed random sequence against each native store and a memory reference. Compare rows and counts after every step.
## Risk Assessment
- [x] Limit the sequence size and report reproducible steps. Use isolated test stores only.
