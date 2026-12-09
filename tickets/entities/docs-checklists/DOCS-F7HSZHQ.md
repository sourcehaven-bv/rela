---
id: DOCS-F7HSZHQ
type: docs-checklist
title: 'Docs: one object key per upload'
completed: "2026-12-09"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: the protocol comment in blob.go (write-once keys, reservations, the Store.Tx lock path), migration 0055 (trigger and rolling upgrade), CollectGarbage (reaping)
- [x] Function/type docs if public API: NewBlobMaintenance (needs a pool), reserveObject, claimReservation, putObject

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: storage details live in the PostgreSQL guide)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new pattern)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog; release notes come from commits)
- [x] API docs updated (if applicable): docs/postgres-backend.md (via GUIDE-postgres-backend): per-upload keys, reservations, rolling-upgrade rule
