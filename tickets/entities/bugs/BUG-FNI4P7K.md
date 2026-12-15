---
id: BUG-FNI4P7K
type: bug
title: Property triggers fire on a decimal list whose values did not change
description: A flows.yaml trigger with on.property on a decimal list fires when an element changes only in form, such as 12.50 to 12.5. The guide says this fires nothing.
priority: low
effort: xs
why1: sameValue passed the whole list to metamodel.CompareDecimals, which accepts one value only, so the code fell back to comparing JSON text.
why2: 'isDecimal returned true for a decimal property without regard to list: true, and sameValue had no branch for a list.'
why3: The decimal fix in BUG-HVJM9BC was tested with single decimals and with string lists, but not with a list of decimals.
why4: entity.SameValue leaves decimals to a caller that has the schema, and neither its doc nor that of CompareDecimals says that a list needs its own step.
why5: 'No shared function compares two property values by their declared type including list: true, so each caller has to handle lists itself.'
prevention: 'TestPropertyTrigger_NonStringValues now has cases for decimal lists (rewritten, changed, reordered, longer, shorter and malformed elements) and integer lists (rewritten and changed).'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Reproduction

Declare a property `{type: decimal, list: true}` and a trigger `on: {entity: X,
property: <that property>}`. Write `["12.50"]` back as `["12.5"]`. The trigger
fires. With a single decimal value it does not. Reported in GitHub issue 300.

## Root cause

`sameValue` in `internal/flowcfg/triggers/engine.go` gave the whole value to
`metamodel.CompareDecimals`. That function does not accept a list, so the code
fell back to a JSON comparison, which sees two different strings.

## Fix

Compare two decimal lists element by element, in order, with the same rule as a
single value. `becomes:` and `from:` are unchanged.
