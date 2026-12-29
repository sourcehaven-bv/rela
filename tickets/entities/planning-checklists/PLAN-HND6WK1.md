---
id: PLAN-HND6WK1
type: planning-checklist
title: 'Planning: Let authorized reviewers close a submitted changeset'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Close is a changeset-wide reviewer decision. Only the count returns.
## Approach
- [x] Gate on proposals:review, refuse proposal mode, reject pending operations atomically and audit provenance.
## Risk Assessment
- [x] Test missing permissions, identity, erased operations, claimed operations and audit with no target details.
