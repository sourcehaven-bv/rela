---
id: PLAN-CG9HU5Y
type: planning-checklist
title: 'Planning: Render single target properties in read-only view tables'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Support one outbound hop on read-only flat table columns only. Preserve literal dotted fields. No predicate, editing or sorting support.

## Approach
- [x] Resolve relation and target property via the metamodel. Batch neighbor IDs through the existing relationColumnTargets and visibleHeaders paths. Test unknown fields, wrong cardinality, redaction and read budgets.

## Risk Assessment
- [x] Never read raw target values or substitute IDs when the target or property is hidden. Fail closed on ambiguous edges and unexpected target types. Read only the served rows. Document the limited scope.
