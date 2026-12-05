---
id: DOCS-UM5AVHU
type: docs-checklist
title: Documentation
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious (godoc on analyzeCache, analyzeKey, analyzeRun, get, keep, readerKeyOf, pairMarkdown and pairedMarkdown)
- [x] Function/type docs if public API (DocumentResponse.HTML and Markdown state the format and that neither is sanitized; changefeed.Bus.Head documented)

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no project-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: follows the per-principal caching rule)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI changes)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: release notes come from PR titles)
- [x] API docs updated (if applicable) (docs/data-entry/api-reference.md: `_analyze` caching, documents as Markdown)
