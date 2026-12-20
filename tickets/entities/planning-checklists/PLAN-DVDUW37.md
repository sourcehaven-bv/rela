---
id: PLAN-DVDUW37
type: planning-checklist
title: 'Planning: Fold id prefix case in gap analysis'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Understanding

- [x] Mixed-case numeric IDs must share a sequence and retain their type. Manual IDs must stay excluded.

## Approach

- [x] Normalize both declared and parsed prefixes in HTTP and service gap reports. Test mixed-case sequences and manual IDs.

## Risk Assessment

- [x] Limit normalization to report keys. Preserve stored spelling and the existing read scope.
