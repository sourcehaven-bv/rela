---
id: IMPL-P2XUOBF
type: implementation-checklist
title: 'Implementation: Batch strict relation reads per validation rule in cold analysis'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Development
- [x] Batch selected relation checks and redacted target headers per rule. Keep single-row and Lua evaluation serial.
## Quality
- [x] Assert issue identities, strict faults, hidden targets and SQL budgets at 10, 50 and 850 tickets.
