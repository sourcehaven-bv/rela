---
id: IMPL-UVQYADE
type: implementation-checklist
title: 'Implementation: Report durable queue state and retry backlog'
started: "2026-12-30"
completed: "2026-12-30"
status: done
---

## Development
- [x] Add an operator command for per-state counts and due work with no job payload reads.
## Quality
- [x] Test a schema-pinned queue, missing tables, unrelated work, backoff, text and JSON.
