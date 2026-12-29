---
id: IMPL-1FGF5BW
type: implementation-checklist
title: 'Implementation: Failed assembly leaks mail, GC and soft-delete goroutines'
started: "2026-12-29"
completed: "2026-12-29"
status: done
---

## Development
- [x] Isolated shutdown in lifecycle.go and combined startup and shutdown ownership for the three background workers. Added concurrent Close and CloseAssembly checks.
## Quality
- [x] Forced a missing form after workers start. Removing the stop call with a temporary Go overlay caused goleak to report all three worker types. Targeted tests passed under the race detector. Architecture and focused lint passed.
