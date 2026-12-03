---
id: DOCS-HTIVRK9
type: docs-checklist
title: 'Docs: List rows carry per-field _versions'
completed: "2026-12-03"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no README-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new pattern; extends TKT-2VDVHF tokens)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repository keeps no changelog file; release notes come from PR titles)
- [x] API docs updated (if applicable)

`docs/data-entry/api-reference.md`, per-field preconditions section (PR #208).
`FieldVersions` godoc in `pkg/apiwire/v1/responses.go`.
