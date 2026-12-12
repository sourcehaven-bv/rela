---
id: DOCS-FI739DX
type: docs-checklist
title: 'Docs: Field restrictions on a face should also protect the body text'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Code Documentation

- [x] Comments where logic isn't obvious (acl.ContentField, writeUniverseFor, CheckContentWrite, FieldWriteGate.CheckContentWrite, withoutUnchanged)
- [x] Function/type docs if public API (acl.ContentField, affordances.CheckContentWrite, WriteGate.CheckContentWrite)

## Project Documentation

- [x] ~~README updated~~ (N/A: no README content covers field grants)
- [x] ~~AGENTS.md updated~~ (N/A: no new code pattern)
- [x] ~~Help text accurate~~ (N/A: no CLI changes)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog; release notes come from PR titles)
- [x] API docs updated: GUIDE-acl-overview "The body text in a field block" and GUIDE-acl-security field-write section, upgrade notes and the uncovered-writes list; docs/ regenerated with `just docs`
