---
id: IMPL-FZSHFTW
type: implementation-checklist
title: 'Implementation: A postgres CLI process consumes and drops scheduler jobs'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Development

- [x] Open producer-only durable queues for ordinary CLI commands and auxiliary projects. Start workers for rela scheduler. Leave in-memory queues unchanged.

## Quality

- [x] An isolated PostgreSQL instance passed queue handoff, concurrent close, tenant CLI, tenant profile and scheduler tests.
