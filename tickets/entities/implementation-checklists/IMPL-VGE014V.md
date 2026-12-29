---
id: IMPL-VGE014V
type: implementation-checklist
title: 'Implementation: Back up and restore SQLite databases to verified new files'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Development
- [x] Copy committed pages to private staging and validate before linking a new destination.

## Quality
- [x] Exercise WAL and CLI restore, cancellation, corrupt input and no overwrite. Validate architecture.
