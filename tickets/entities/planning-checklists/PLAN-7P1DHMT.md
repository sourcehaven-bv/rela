---
id: PLAN-7P1DHMT
type: planning-checklist
title: 'Planning: rela-desktop writes a minimal schema with keys that do not exist (entity_types/relation_types)'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Understanding

- [x] New local projects must have the same valid starter schema as the CLI.

## Approach

- [x] Delegate to projectsetup.Initialize and test the public localdir entry point against the default schema.

## Risk Assessment

- [x] Keep the existing directory requirement and check reinitialization refuses existing schemas. Only new projects get the CLI layout.
