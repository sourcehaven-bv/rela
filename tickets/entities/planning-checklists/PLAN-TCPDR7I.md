---
id: PLAN-TCPDR7I
type: planning-checklist
title: 'Planning: Back up and restore SQLite databases to verified new files'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Understanding
- [x] Copy a SQLite database to a new file and restore a backup to another new file. Explicit paths, no overwrite or migrations. Disk configuration and external data are outside the database.

## Approach
- [x] Use the existing modernc SQLite online backup API to include committed WAL pages. Stage a private file beside the destination, verify it in isolation and publish via a no-clobber hard link. Share the verified copy primitive across commands.

## Risk Assessment
- [x] Source is read-only. Reject missing or unrelated files, stale destination sidecars and existing destinations. Exercise cancellation, path escaping, committed data and masked permissions. Treat backup files as sensitive and trusted. Medium effort.
