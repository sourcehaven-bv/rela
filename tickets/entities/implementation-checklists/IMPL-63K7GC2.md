---
id: IMPL-63K7GC2
type: implementation-checklist
title: 'Implementation: rela-desktop writes a minimal schema with keys that do not exist (entity_types/relation_types)'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Development

- [x] Use metamodel.DefaultMetamodelYAML directly. The full initializer would change .gitignore and layout, and introduce a forbidden localproject dependency.

## Quality

- [x] TestInitAndFind checks missing directory, default schema, discovery and repeated initialization. Both local project packages passed.
