---
id: IMPL-NC2FCYG
type: implementation-checklist
title: 'Implementation: Share OpenAPI generation across simultaneous cold requests'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Development
- [x] Serialize cold work, reuse encoding and protect config snapshots against reloads.
## Quality
- [x] Reproduced redundant builds three times before change. Tests passed under race detector three times after change.
