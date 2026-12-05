---
id: DOCS-NKSTF8W
type: docs-checklist
title: 'Docs: Push date comparisons against today() and now() down to the store'
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious (lowerDate operator mapping, pg calendarDateCond CASE nesting, sqlite date(x) IS x, CanonicalDate UTC rule)
- [x] Function/type docs if public API (store.OrderDate, store.IsCalendarDate, queryplan.Request, predicate.Comparison Date fields, PrefilterSpec.DateFuncs, metamodel.CanonicalDate)

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no README-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: follows the existing order-kind and condition-lowering rules)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI changes; the MCP list_entities filter description is updated)
- [x] GUIDE-mcp-server (date filters, refused shapes) and GUIDE-data-migration (canonicalize_dates) updated in docs-project; docs/ regenerated

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repository has no changelog; the PR body carries the upgrade note)
- [x] ~~API docs updated (if applicable)~~ (N/A: no HTTP API shape change)
