---
id: PLAN-CYE8HY2
type: planning-checklist
title: 'Planning: Show visible changeset operation metadata to reviewers'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Add metadata-only GET for a reviewer using the global permission and read visibility for every operation.
## Approach
- [x] Reuse proposal Ends and world-bound resolver and existing operation metadata wire type. Compute visibility in one deduplicated batch. Preserve proposer routes.
## Risk Assessment
- [x] Require readable endpoints and global reviewer access. Omit hidden entries and refuse wholly hidden selections with 404. Restrict creates to known readable types.
