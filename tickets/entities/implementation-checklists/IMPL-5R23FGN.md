---
id: IMPL-5R23FGN
type: implementation-checklist
title: 'Implementation: Configurable entity change log: combine, hide and show field values'
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Verification

The HTTP change log tests passed, including denial of hidden values.
EntityChanges tests cover combining, pagination and omitted fields. The
visibility, audit, affordances and entity manager package suites passed. Updated
the SQLite import inventory for audit_values and reran
TestDBImportFS_SQLiteTablesAreAccounted successfully. PostgreSQL CI still
requires a successful dependency download.
