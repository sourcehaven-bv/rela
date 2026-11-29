---
id: RES-M4RSM7A
type: research
title: 'Embedded rows: record-style rows stored on the entity'
summary: Compare owned entities, records and an embedded row property for short structured lists; recommend embedded rows
status: open
---

## Problem

Some data is a short, ordered list of structured lines that belongs to one
entity: ingredient lines on a recipe, line items on an invoice, steps in a
procedure. rela has no property kind for it. The current options all fit poorly:

- **Owned entities** (`owning: true`) give every line an id, its own audit,
history, ACL check and search hit. Search shows lines that have no page of their
own.
- **Records** are owned rows, but they are built for time series: `ts` is
required and sets the order, no field can reference an entity, earlier values
are not kept, and roll-ups over records cannot follow `via`.
- **Body lines** (as `body_tasks`) need a fuzzy parser in core.

Trigger: a gap analysis of recipe apps (HomeNom, Mealie, Paprika), where a
scaled shopping list needs ingredient quantities summed across a meal plan.

## Context

- `list: true` holds scalar values only; there is no object or row type.
- Records already validate typed `fields:`; that engine could be shared.
- Roll-ups: `sum` exists; there is no multiplier, and a far entity reached
along several paths counts once.
- `PatchEntity` replaces a named property as a whole.

## Options

### A. Owned entities plus UI and search grouping

Keep one entity per line. Add an inline editable-table editor with
paste-to-rows, a duplicate that copies owned items, and search hits grouped
under the owner (grouped in the query, before paging).

- Pro: no new storage concept; per-line relations, ACL and workflow.
- Con: per-line identity overhead stays; references are real relations.

### B. Generalize records into owned rows

Add reference fields, position-based order and versioning to records.

- Pro: reuses an existing subsystem.
- Con: one subsystem would serve two jobs (unbounded time series and
bounded authored lists) with different lifecycles.

### C. Embedded rows (record-style rows stored on the entity)

A new property kind with record-style `fields:`, stored as a list on the entity
(YAML list of maps on fs, jsonb on postgres), with a required `max:`.

```yaml
ingredients:
  rows:
    max: 200
    fields:
      qty:  {type: decimal, scale: 3}
      unit: {type: unit}
      item: {ref: ingredient}
      note: {type: string}
```

Comes free with the owner: history, audit, soft delete, ACL (a `visible:` grant
hides the whole list), search (rows fold into the owner's search text),
duplicate, rename and delete.

Open design questions:

1. Stable row keys, unique within the entity, for the UI, patches and
comment anchors.
2. Row operations in `entity.Patch` (upsert, delete, move by key), after a
first version that replaces the whole list.
3. References: (a) derive virtual relations on write, so the tracer,
`related(...)`, backlinks and roll-ups see them; or (b) index refs and teach
`relresolve` and roll-ups to read rows. Leaning to (a).
4. A row quantifier in filters, such as `any(ingredients, item == X)`,
lowered to SQL on postgres; kept out of `visible:` `when:` at first.
5. Roll-ups over rows (`rows: ingredients, sum: qty`), and a weighted
multiplier along `via` that counts per path, not per entity.
6. Form widget, API, Lua and MCP shapes, field validation, data migration
for renamed fields, export.

Rule for choosing: embedded rows for bounded, authored, versioned lines; records
for unbounded, appended time series; owned entities when a line needs its own
ACL, relations, workflow or place on a board.

### Related: a `quantity` type

A decimal with a unit from a schema-declared unit table with dimensions. Sums
only within one dimension; units that do not convert stay separate. Needed for
scaled sums; useful outside recipes too.

## Recommendation

Option C, with a shared `fields:` engine for records and embedded rows, and
virtual relations for references. Do owned-item search grouping (option A's
search part) separately, since subtasks need it regardless. A scaled shopping
list stays a Lua action that writes list entities; it is mutable state, not a
roll-up. Next step: threat model and design review for C.
