---
id: DOCS-3HPSITE
type: docs-checklist
title: 'Docs: Marketing site and docs restructure'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: the proxy docstring states what a proxy must do (strip the client's assertion header, sign per request) and its local-only limits
- [x] ~~Function/type docs if public API~~ (N/A: no new Go API)

## Project Documentation

- [x] README updated (if applicable): the docs table links the new scenario and guides
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new code patterns)
- [x] Help text accurate (if CLI changes): the rela-server -jwt-header help no longer names a private product

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo keeps no changelog; release notes come from commits)
- [x] API docs updated (if applicable): docs/data-entry/api-reference.md gains an overview of endpoints, auth and errors
