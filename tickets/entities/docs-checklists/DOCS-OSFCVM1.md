---
id: DOCS-OSFCVM1
type: docs-checklist
title: 'Docs: Lists that show several entity types'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious (doc comments on multiTypeListPage, ListConditionID, pushdownOrder, listPageIn)
- [x] Function/type docs if public API (ListTypes, SharesProperty, listRows and liveListRowsPath in the SPA)

## Project Documentation

- [x] ~~README updated~~ (N/A: the README does not describe list config)
- [x] ~~AGENTS.md updated~~ (N/A: no new pattern; the route reuses the gated list pipeline)
- [x] ~~Help text accurate~~ (N/A: no CLI changes)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog file; release notes come from the PRs)
- [x] API docs updated (GUIDE-data-entry: new section Lists with several types, with GET /api/v1/_lists/{id}/rows, its parameters, limits and _actions; docs/data-entry.md regenerated)
