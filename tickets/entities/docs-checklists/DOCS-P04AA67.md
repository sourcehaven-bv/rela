---
id: DOCS-P04AA67
type: docs-checklist
title: 'Docs: before-save hooks (ELLWKUM)'
completed: "2026-11-30"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: package docs of internal/savehook, doc comments on HookProgram, SaveHooks, runSaveHook, hookCreate, hookedConflictError and retryLimit
- [x] Function/type docs if public API: every exported symbol in internal/lua/hook.go, internal/savehook and entitymanager/savehook.go is documented

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: the guides cover the feature)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: follows the TxHooks and consumer-side interface patterns)
- [x] Help text accurate (if CLI changes): rela validate and rela flow validate report hooks: problems with their key

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the changelog page is generated from release notes, which come from PR titles)
- [x] API docs updated (if applicable): docs/flows.md "Before-save hooks", docs/lua-scripting.md "Before-save hook mode", docs/hooks.md recipes
