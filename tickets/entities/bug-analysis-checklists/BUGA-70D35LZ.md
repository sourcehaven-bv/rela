---
id: BUGA-70D35LZ
type: bug-analysis-checklist
title: 'Analysis: Validation rules that did not run are reported nowhere'
started: "2026-12-12"
completed: "2026-12-12"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally
- [x] Minimal reproduction steps documented
- [x] Environment/conditions noted

A rule `then: ["count_relations(entity, 'x')>=1"]` on a type without that
property reports every entity as a violation and no load error. A rule `when:
["nope=x"]` reports nothing at all. Reproduced on develop with a
`validation.Service.Check` test; any backend.

## Root Cause

- [x] Immediate cause identified (why1)
- [x] Contributing factors found (why2-3)
- [x] Systemic cause explored (why4-5)

## Fix Planning

- [x] Fix approach determined
- [x] Regression test planned
- [x] Related areas checked for similar issues

Fix: `validation.CheckRules(meta)` checks every rule against the types it
applies to: clause parse, unknown or roll-up property, operator and literal for
the type, condition compile. Only a clause the predicate engine cannot express
but the legacy matcher accepts keeps the fallback (sentinel
`predicatefns.ErrNotTranspilable`). For a rule without `entity_type:`, a `when:`
property a type lacks excludes that type. `rela validate`, the app build and
Configure call it, so a broken rule refuses the schema. `validation.Result.Errors()`
builds one `RuleError` list from the load errors, script errors and unread rows;
`rela analyze validations -o json` and `rela validate -o json` carry it as
`errors`, and MCP `analyze` builds the same list with
`validator.RuleResult.Errors`. None of them report "passed" when a rule did not
run. Unknown `has_relation`/`count_relations` errors name
`related(...)` and `relations:`.

Tests: CheckRules table test; one test per JSON/MCP surface with a failing rule.
Similar areas: writerule already refuses; trigger conditions are compiled at
build; `CheckRule` returned an empty result on a parse error.
