---
id: PLAN-ZSJ430X
type: planning-checklist
title: 'Planning: Share OpenAPI generation across simultaneous cold requests'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Reproduced seven JSON encodes per simultaneous seven-request burst.
## Approach
- [x] Serialize cold work. Snapshot model and config together, retain parallel cache hits.
## Risk Assessment
- [x] Reject stale publication after invalidation. Do not hold configuration lock across callbacks. Test bursts and concurrent reloads with the race detector.
