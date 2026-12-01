---
id: DOCS-RFTHQFG
type: docs-checklist
title: 'Docs: Markdown fields in declarative webhooks'
completed: "2026-12-01"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious: `validateWebhookMarkdown` godoc explains why markdown is refused outside create content
- [x] Function/type docs if public API: `Webhook.Markdown`, `ingestspec.TemplateRefs`, `ValueRaw`/`ValueMarkdown` docs updated

## Project Documentation

- [x] ~~README updated (if applicable)~~ (N/A: no project-level change)
- [x] ~~AGENTS.md updated (if new patterns)~~ (N/A: no new pattern)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## User-facing Documentation

- [x] `docs/webhooks.md`: new "Markdown fields" section with the option, its limits and the cross-writer caveat

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the release changelog is generated from commits)
- [x] ~~API docs updated (if applicable)~~ (N/A: config option, no API change)
