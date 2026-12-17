---
id: DOCS-1JRY3H3
type: docs-checklist
title: 'Docs: Entity page tabs: scope rows along a relation path or recursively'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API: PageTabScope (along, max_depth), ResolveWalk, metamodel.ResolveAlong/AlongRules/AlongStep, visibility.Rollups.Reach, SidebarPageTab.Scope "along"

## Project Documentation

- [x] ~~README updated~~ (N/A: no project-level change)
- [x] ~~AGENTS.md updated~~ (N/A: reuses the existing along walk and visibility pattern; no new convention)
- [x] ~~Help text accurate~~ (N/A: no CLI change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog)
- [x] API docs updated: GUIDE-data-entry "Rows along a path" section, the entity page scope list and the dashboard card `scope` row; GUIDE-acl-security describes the per-hop gate, caps and the 422 signal; docs/ regenerated
