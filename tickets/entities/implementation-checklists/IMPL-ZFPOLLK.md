---
id: IMPL-ZFPOLLK
type: implementation-checklist
title: 'Implementation: Trace direct schema field references in app configuration'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Development
- [x] Typed direct field lookups across lists, boards and wizard steps. Deterministic paths and explicit limits in text and JSON.

## Quality
- [x] Tested aliases, multiple types, unknown targets, absent and malformed configuration, and ordered results. Ran against ticket.status on the tickets project. Architecture lint passed.
