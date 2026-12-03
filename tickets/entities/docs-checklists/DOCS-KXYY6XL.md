---
id: DOCS-KXYY6XL
type: docs-checklist
title: 'Docs: Detail view as a tab of an entity page'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: PageTab.Detail, PageHeader.ReplacesDetail, validateDetailPages, PageTab.Destination (no destination for a detail tab), EntityView (redirect, sidebar wait)
- [x] Function/type docs if public API: SidebarPage gains replaces_detail through PageHeader; documented on the field and in frontend/src/types/config.ts

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no project-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: follows the existing root-scoped tab pattern)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI changes)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog; release notes come from commits)
- [x] API docs updated (if applicable): docs/data-entry.md (via GUIDE-data-entry) documents `detail: true` and `replaces_detail` under Entity pages
