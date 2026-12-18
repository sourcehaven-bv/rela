---
id: DOCS-BPG6831
type: docs-checklist
title: 'Docs: list group colours (TKT-2H2AH08)'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious (ListGroup.Class is serve-time only; validateListGroupColors skips relation groupings)
- [x] Function/type docs if public API (ListGroup, ResolveListGroupClasses, ColorNames)

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no README change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: follows the existing serve-time class pattern of kanban cells)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo has no changelog)
- [x] API docs updated (if applicable) (GUIDE-data-entry: Color names and the group_by groups table; regenerated docs/data-entry.md)
