---
id: DOCS-LZL2H7N
type: docs-checklist
title: 'Documentation: Notifications for watchers and assignees'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API

`NotifyTarget`, `RecipientSource`, `Engine.WatchesComments`, `Runner.Notify`,
`comments.AddedHook`, `commentTriggers`, `RelationToggle` and
`v1.RelationToggle` carry their contracts.

## Project Documentation

- [x] ~~README updated~~ (N/A: no project-level surface change)
- [x] ~~AGENTS.md updated~~ (N/A: no new pattern)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI flag change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo has no CHANGELOG; release notes come from PR titles)
- [x] API docs updated (if applicable)

**User-facing docs updated:**

1. `GUIDE-flows.md` → `docs/flows.md`: the `commented` event, the `notify.to`
list and spec table, `about: target`, the cap and order, `on_repeat: bump`, and
the sections on assignees and watchers, linked persons and comments.
2. `GUIDE-data-entry.md` → `docs/data-entry.md`: the Relation toggles section
and the multi-hop notify refusal in the Configure list.
3. `GUIDE-acl-security.md` → `docs/acl-security.md`: the multi-hop notify
refusal in the Configure trigger checks.

Docs were edited at the source and regenerated with `just docs`.
