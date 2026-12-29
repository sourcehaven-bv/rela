---
id: IMPL-B4Y6CP2
type: implementation-checklist
title: 'Implementation: GraphCount total under a world with Any differs between naive and pgstore'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Development
- [x] Reproduced a total of two instead of three on memory. Resolve the world before branch restrictions for the denominator and keep the existing matched rows. Reuse the same scan.

## Quality
- [x] The new world regression checks Any and top-level FaceIn. Removed the differential comparison exception. World and graph differential suites passed on memory, files, SQLite and an isolated PostgreSQL test database.
