---
id: PLAN-QSYR232
type: planning-checklist
title: 'Planning: Report durable queue state and retry backlog'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Show PostgreSQL operators how many background jobs are waiting or retrying without exposing job content.
## Approach
- [x] Use the existing tenant selection and aggregate River states for the Rela queue. Support text and JSON.
## Risk Assessment
- [x] Pin the resolved schema and never start a queue or run migrations. Verify an empty queue and tenant isolation.
