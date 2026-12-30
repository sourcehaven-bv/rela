---
id: PLAN-XUSA3TC
type: planning-checklist
title: 'Planning: Report migration readiness and pending data-only files to CI'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Support CI checks for unapplied files including shape-preserving migrations.
## Approach
- [x] Reuse the read-only gate and count pending files by name. Add an opt-in strict exit and a JSON report.
## Risk Assessment
- [x] Avoid data values and preserve default exit behavior. Test in-sync, unbaselined and pending states.
