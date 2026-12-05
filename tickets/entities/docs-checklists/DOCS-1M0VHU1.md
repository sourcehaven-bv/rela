---
id: DOCS-1M0VHU1
type: docs-checklist
title: 'Docs: S3 object storage for attachment bytes'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: backend option documented in the PostgreSQL guide)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new cross-cutting pattern; the lock protocol is documented in pgstore/blob.go)
- [x] Help text accurate (if CLI changes)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repository keeps no changelog file; release notes come from PRs)
- [x] API docs updated (if applicable): GUIDE-postgres-backend gains "Attachment storage" and the tenant erase note; docs/postgres-backend.md regenerated
