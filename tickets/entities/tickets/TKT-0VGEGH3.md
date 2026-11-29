---
id: TKT-0VGEGH3
type: ticket
title: 'Embedded rows v1: rows property kind, validation and roll-up'
kind: enhancement
priority: medium
effort: l
started: "2026-11-28"
completed: "2026-11-29"
status: done
---

## Description

First slice of FEAT-PULEF9Y (research RES-M4RSM7A, option C): a `rows:` property
kind.

In scope:
- Schema: `rows: {max, fields}` on an entity property; fields reuse the record field rules (scalar built-ins and enums). `max` is required. The field name `key` is reserved for later stable row keys.
- Write validation: the value is a list of maps. A structure error (not a list, more rows than `max`, a row that is not an object, an unknown field, a nested cell) refuses the write. A wrong cell value, such as a missing required field, is a warning like any other property.
- Roll-up over rows: `rollup: {rows: <prop>, count|sum: <field>}` computed from the entity itself.
- Docs in docs-project.

Out of scope (follow-up tickets): reference fields and virtual relations, row
keys and row-level patch operations, row filters (`any(...)`), weighted
roll-ups, the form widget, and search (row text in the owner search text, moved
out in planning: it needs IndexText, MatchTextFields, bleve and a search_text
backfill together).
