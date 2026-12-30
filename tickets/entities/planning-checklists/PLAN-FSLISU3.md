---
id: PLAN-FSLISU3
type: planning-checklist
title: 'Planning: Preview and install pinned standalone schema packages'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Understanding
- [x] Add an offline schema-only installer. Preview without writes and require a matching digest to apply.
## Approach
- [x] Use isolated package inspection and overlay the proposed include for strict validation against the project. Preserve unrelated YAML bytes.
## Risk Assessment
- [x] Serialize installers. Check existing files for collisions and symlinks. Publish root last. Test changes between preview and apply and failed validation.
