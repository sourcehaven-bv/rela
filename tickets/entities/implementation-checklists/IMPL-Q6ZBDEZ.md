---
id: IMPL-Q6ZBDEZ
type: implementation-checklist
title: 'Implementation: Render single target properties in read-only view tables'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Development
- [x] Share path validation and batch target reads through the existing world-aware header resolver. Local dotted properties win. Emit typed cells and keep the original column on the wire.

## Quality
- [x] Test missing and withheld neighbors, hidden properties, visible fields, type restrictions and configuration errors. The query-budget fixture replaces a relation column with a property path and verifies the unchanged budget. Architecture lint passed.
