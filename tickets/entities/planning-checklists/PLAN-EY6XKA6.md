---
id: PLAN-EY6XKA6
type: planning-checklist
title: 'Planning: Batch strict relation reads per validation rule in cold analysis'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Measure cold rule reads for many tickets with shared targets.
## Approach
- [x] Group strict edges and resolve unique ids in the same reader and world for one rule.
## Risk Assessment
- [x] Preserve direction and face ownership. Propagate gate faults. Compare with single reads under different policies.
