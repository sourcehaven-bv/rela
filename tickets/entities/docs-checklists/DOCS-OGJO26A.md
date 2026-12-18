---
id: DOCS-OGJO26A
type: docs-checklist
title: Docs for TKT-WA83CC6
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious: why a stored old name gets its own error, and why an old name on disk is refused (`appbuild.RenameOldProjectConfig`)
- [x] Function/type docs if public API: godoc on `RenameOldConfig`, `IsOldConfigInDatabase`, `Loader.Rename` and the new errors

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no README change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new pattern)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## User-facing Documentation

- [x] GUIDE-desktop describes the rename offer; docs/desktop.md regenerated

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the release changelog is generated from commits)
- [x] ~~API docs updated (if applicable)~~ (N/A: no HTTP API change)
