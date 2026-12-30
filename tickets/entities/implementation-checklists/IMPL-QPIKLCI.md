---
id: IMPL-QPIKLCI
type: implementation-checklist
title: 'Implementation: Suggest targeted repairs for failed project health checks'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Development
- [x] Add check-specific repair hints and name the first blocked prerequisite in JSON and text. Keep optional file omissions and warnings separate.
## Quality
- [x] Run doctor on valid starters and broken configuration in subprocesses. Check quiet mode, unchanged files, JSON diagnostics, exit codes and blocked checks.
