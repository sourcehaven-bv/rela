---
id: DOCS-VYS4HPJ
type: docs-checklist
title: 'Documentation: Client ceiling relation_writes axis'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API

`Restriction.RelationWrites` documents the key; `validateCeilingRelationWrites`,
`confersRoles`, `compiledCeiling.opensRelation`,
`compiledCeiling.explainOpenedRelationDenial` and
`compiledCeiling.permitsRelationWrite` carry their contracts. The
`RelationWriteGrant` godoc conjunction now names the opening.

## Project Documentation

- [x] README updated (if applicable) — N/A: no project-level surface change.
- [x] ~~AGENTS.md updated~~ (N/A: no new pattern; the change follows the existing ceiling rules in .agents/rules/acl-ceiling.md)
- [x] ~~Help text accurate (if CLI changes)~~ (N/A: no CLI change)

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo has no CHANGELOG; release notes come from PR titles)
- [x] API docs updated (if applicable)

**User-facing docs updated:**

1. `docs-project/entities/guides/GUIDE-acl-overview.md` → `docs/acl-overview.md`:
new section "Letting a client write one kind of edge" (example, the rules, verb
narrowing through permissions, scopes, audit, cascade delete), and a pointer
from the relation_grants section.
2. `docs-project/entities/guides/GUIDE-acl-security.md` → `docs/acl-security.md`:
the security argument for `relation_writes:` in the client attenuation section.

Docs were edited at the source and regenerated with `just docs`.
