---
id: BUG-HVJM9BC
type: bug
title: Property triggers never fire on non-string values
description: A flows.yaml trigger with on.property on an integer, decimal, boolean or list property never fires from the API or web app.
priority: high
effort: s
why1: matchesPropertyChange compared Entity.GetString of the old and new entity, and GetString returns an empty string for any non-string value, so both sides were empty and the rule never matched.
why2: The trigger engine was written when trigger properties were status-like strings; it reused the string accessor instead of comparing values the way the flow engine's ChangedProps does.
why3: Engine tests built entities with string values only, and the CLI stores typed input as strings, so every existing path that exercised a property trigger passed.
why4: No test drove a property trigger through the API with a JSON-typed value; the HTTP tests used created triggers only.
why5: Value comparison for change detection has no single shared helper; each engine picked its own accessor, and a string accessor silently returns empty for other types.
prevention: entity.SameValue is now the one value-equality rule shared by the trigger engine and the flow engine, and TestPatch_IntegerPropertyFiresTrigger drives a property trigger through the PATCH handler with a JSON number, so a string-only comparison fails the build.
started: "2026-12-07"
completed: "2026-12-07"
status: done
---

## Reproduction

A schema with an integer property and a trigger `on: {entity: X, property: <that
property>}` with a `set:` output. A PATCH through the API with a JSON number, or
the web app's inline edit, does not fire the trigger. Through the CLI it fires,
because the CLI stores the value as a string. Seen on rela 26.12.0 with the
SQLite build.

## Root cause

`matchesPropertyChange` in `internal/flowcfg/triggers/engine.go` compared
`Entity.GetString` of the new and old entity. `GetString` returns "" for any
non-string value, so old and new were both "" and the rule never matched.
`becomes:` and `from:` had the same problem.

## Fix

Compare the values type-aware: a decimal property compares by number first
(`metamodel.CompareDecimals`), otherwise values are equal when they are
deep-equal or encode to the same JSON, so 1 and 1.0 are the same value. A list
of decimals uses the deep-equal or JSON comparison. Absent, null and "" mean not set.
`becomes:` and `from:` match against the YAML scalar as follows. A decimal
property compares by number through `metamodel.CompareDecimals`, so "12.50" and
12.5 are the same. A string value matches the scalar exactly, and a bool matches
`true` or `false` in any case. Any other number is compared with
`CompareDecimals` too. Only when that does not apply, as for a list, is the
scalar read as JSON and compared with `entity.SameValue`.
