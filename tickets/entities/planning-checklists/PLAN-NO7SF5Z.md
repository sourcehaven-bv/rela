---
id: PLAN-NO7SF5Z
type: planning-checklist
title: 'Planning: Compare working configuration against a Git revision'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Extend rela config diff with a revision comparison that includes semantic schema compatibility, configuration paths and protected changes. Preserve existing step reports.
## Approach
- [x] Use the project Git tree reader and existing config pipeline, compare schema projections and return deterministic metadata.
## Risk Assessment
- [x] Reject invalid revisions and incomplete reads, exclude raw values, keep existing allowlists and do not write files.
