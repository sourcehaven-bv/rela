---
id: DOCS-RVJGAGO
type: docs-checklist
title: 'Docs: Leave stored values out of migrate data output'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: hiddenValue, Exec.valueText, Exec.scriptError and Exec.gatePrint say why values stay out of the output
- [x] Function/type docs if public API: Deps.ShowValues and MigrateDataCmd.ShowValues

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no README-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new pattern)
- [x] Help text accurate (if CLI changes): `--show-values` help on `rela migrate data`

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog; release notes come from commits)
- [x] API docs updated (if applicable): docs/cli-reference.md lists `--show-values`; docs/data-migration.md explains that output leaves stored values out
