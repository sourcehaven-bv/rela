---
id: DOCS-91E6MME
type: docs-checklist
title: 'Documentation: related() without type= on a union-target relation'
status: done
---

<!-- @managed: agent-workflow v1 -->

## Code Documentation

- [x] Comments where logic isn't obvious
- [x] Function/type docs if public API

`predicatefns.ExpandTraversal`, `IsUnionTraversal`,
`queryplan.ScopeUnionTraversal`, `relresolve.Answer` and
`affordances.refuseUnionTraversal` document when an untyped union expands, why
property constraints and intermediate hops stay refused, and why acl.yaml
refuses it. `TraversalIndexSpecs` documents that the shape derives no index,
which agrees with validation.

## Project Documentation

- [x] README updated (if applicable) — N/A: no project-level surface change.
- [x] ~~AGENTS.md updated~~ (N/A: no new pattern; the existing visible: lowering rule already covers the refusal.)
- [x] Help text accurate (if CLI changes) — N/A: no new or changed command.

## External Documentation

- [x] ~~Changelog entry added~~ (N/A: the repo has no CHANGELOG file; release notes come from PR titles.)
- [x] API docs updated (if applicable)

**User-facing docs updated:**

1. `docs-project/entities/guides/GUIDE-schema.md` → regenerates `docs/schema.md`. The `related(...)` constraints paragraph says `type` may be left out on the last relation when no property is constrained, that each type is checked on its own, what happens when one cannot be checked, and that acl.yaml always needs `type`.
