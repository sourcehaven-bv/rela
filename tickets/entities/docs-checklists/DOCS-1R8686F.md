---
id: DOCS-1R8686F
type: docs-checklist
title: 'Documentation: Move UI-only data-entry.yaml blocks under ui.deck'
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: README does not describe data-entry.yaml keys)
- [x] AGENTS.md updated (if new patterns)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## External Documentation

- [x] Changelog entry added
- [x] API docs updated (if applicable)

Notes: GUIDE-data-entry and docs/data-entry.md describe `ui.deck`;
internal/httpapi/AGENTS.md updated; the release note (config move, Configure
writes pending migrations, Go API break) is in the PR and goes into the release
header with the next release.
