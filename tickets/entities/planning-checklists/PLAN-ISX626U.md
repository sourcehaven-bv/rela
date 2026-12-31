---
id: PLAN-ISX626U
type: planning-checklist
title: 'Planning: Locate direct property references across policy and flow triggers'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Report direct property references across config files with optional source positions.
## Approach
- [x] Use typed ACL and trigger parsers, locate matching scalars in the loaded YAML and sort by path.
## Risk Assessment
- [x] Never claim an inferred line for a migrated or merged key. Test aliases, missing files and unrelated fields.
