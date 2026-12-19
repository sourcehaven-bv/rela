---
id: DOCS-OOSYKJY
type: docs-checklist
title: 'Documentation: Proposals follow deletes, purges and renames'
completed: "2026-12-15"
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API (`proposals.Sweeper`, `SweepDeps`, `LongLook`, `Upkeep.MoveFaces`, `Erasure`, `SoftDeleter.MarkedFaces`, the face-move journal)

## Project Documentation

- [x] ~~README updated~~ (N/A: no change to the getting-started flow)
- [x] ~~AGENTS.md updated~~ (N/A: no new rule for other code; the follow-up contract is in the godoc of the hooks and the sweep)
- [x] Help text accurate (`rela proposals forget-user`, the purge commands' proposal erasure)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repository has no changelog file)
- [x] User guides updated (`GUIDE-audit-log`: the `erase-proposals` record; `GUIDE-cli-reference`: `rela proposals forget-user`; `docs/` regenerated)
- [x] ~~API docs updated~~ (N/A: no HTTP API change; production wiring comes with TKT-45J3MAF)
