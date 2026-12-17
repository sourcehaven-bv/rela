---
id: DOCS-P2KKJOJ
type: docs-checklist
title: 'Docs: TKT-NIJ7YF5'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: why the key is refused outside an entry properties section
- [x] Function/type docs if public API: godoc on `ViewSection.HideEmptyFields`, `v1.ViewSection.Hide`, `v1.SectionHideEmptyFields`; commentlint gate clean

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no project-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new convention)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## User-facing Documentation

- [x] `GUIDE-data-entry.md`: key table row and a "Hiding empty fields" section; regenerated with `scripts/generate-docs.sh`
- [x] ~~Security guide~~ (N/A: presentation only; no ACL change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the release changelog is generated from commits)
- [x] API docs updated (if applicable): `docs/data-entry/api-reference.md` names the `empty_fields` value of `hide`
