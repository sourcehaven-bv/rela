---
id: DOCS-1BD3EXE
type: docs-checklist
title: Documentation
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious (godoc on liveWatch.watch, runWatchRound, watchSlotsKey and liveHub.watchRounds explains who Watch accepts and how round reads are bounded)
- [x] Function/type docs if public API (the uihost.Host.Watch godoc states the accepted callers and the caps)

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no user-facing change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new convention; the DEC-QN21QLD amendment records the rule)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI changes)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: release notes come from PR titles)
- [x] ~~API docs updated (if applicable)~~ (N/A: no HTTP API change; the in-process seam is documented in godoc and DEC-QN21QLD)
