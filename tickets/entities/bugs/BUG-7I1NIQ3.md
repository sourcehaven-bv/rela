---
id: BUG-7I1NIQ3
type: bug
title: Validation rules that did not run are reported nowhere
description: 'A broken when:/then: clause makes every entity a violation or silently skips the rule, and JSON and MCP output hide rules that did not run.'
priority: high
why1: matchFilters treats every CompileFilter error as an untranspilable clause and falls back to filter.MatchAll; that also fails on an unknown property and the caller reads the error as no match. The JSON and MCP writers drop LoadErrors and ScriptErrors.
why2: 'when:/then: clauses are never checked against the schema before a run; their errors appear per entity, where they look like a verdict.'
why3: The RR-FI4DYL fallback gave one error class to valid-but-untranspilable and invalid clauses; the LoadErrors channel was later wired into the text renderers only.
why4: Validation-rule checks are split over the loader (faces:, enforce:), the Configure-only CheckSchemaCompiles and the run itself; no single check runs on every entry point.
why5: No shared error DTO or test requires every surface that renders a validation Result to carry its errors.
prevention: CheckRules compiles every validation rule at schema load and refuses a broken one; machine-readable surfaces carry an errors list so a rule that did not run is never reported as passing (AM-validation-rules-compiled-at-load).
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

## Description

A schema `validations:` rule can fail without anyone being told.

1. A `when:` or `then:` filter clause on a property the type does not declare
(for example `count_relations(entity, 'x') >= 1` written as a filter clause,
which parses as a property name) makes `predicatefns.FromFilter` fail.
`matchFilters` falls back to `filter.MatchAll`, which also fails. In `then:`
every candidate becomes a violation; in `when:` the rule never applies. No error
is reported. `CheckRule` also returns an empty result when `filter.ParseAll`
fails.
2. `rela analyze validations -o json`, `rela validate -o json` and the MCP
`analyze` tool (check `validations`) drop load and script errors. MCP can answer
"All N validation rules passed" while a rule did not run.
3. `has_relation` and `count_relations` are not available in validation
conditions. The error says only `unknown function`.

## Expected

- The schema refuses to load when a `when:`/`then:` clause does not parse,
names an undeclared or roll-up property, or uses an operator the property's type
does not support. For a rule without `entity_type:`, a `when:` property that
some types lack excludes those types; one that no type has is an error, and so
is a `then:` property missing on any type the rule applies to.
- The fallback to the legacy matcher stays only for clauses the legacy matcher
accepts and the predicate engine cannot express (fuzzy with wildcard,
RR-FI4DYL). That set is decided at load.
- JSON and MCP output carry an `errors` list (rule, kind, entity id, message)
next to the violations, set the status to error, and never report "passed" when
a rule did not run.
- An unknown `has_relation`/`count_relations` in a validation condition names
the replacement: `related(entity, '<rel>')` for existence, the rule's
`relations:` block for counts.
