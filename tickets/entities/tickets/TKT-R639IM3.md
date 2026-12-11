---
id: TKT-R639IM3
type: ticket
title: Lists that show several entity types
kind: enhancement
priority: medium
effort: xl
started: "2026-12-10"
completed: "2026-12-11"
status: done
---

## Description

A data-entry list (`lists:` in `data-entry.yaml`) takes exactly one
`entity_type`. Operators want one list that shows rows of several types, for
example:

- "Assigned to me" across `ticket` and `bug`.
- Every variant of an abstract type (`abstract: true` + `extends:`), such as all `isms.*` tasks.
- A triage inbox of everything in status `new`, whatever its type.

Today they build one list per type, or a view section, which is not paged, has
no filter controls and no create button.

This ticket is a discussion first: choose the config shape and the semantics,
then decide scope.

## What exists

- `dataentryconfig.List.EntityType` is a single string. The list pipeline (`internal/httpapi/list_pipeline.go`) builds one `store.GraphQuery` with one `EntityType`.
- Abstract types expand to their variants "wherever the schema takes a set of types" (`internal/metamodel/namespaces.go`). Naming an abstract type where one type is needed is a load error.
- View sections already render mixed-type collections with `fields_by_type` / `columns_by_type` (TKT-HF0D5W).
- Calendars take several `sources:`, one per type.
- Search already spans types.

## Open questions

1. Config shape: `entity_types: [a, b]`, an abstract type name in `entity_type`, or both?
2. Columns: shared columns only, per-type columns (`columns_by_type`), or both?
3. Sort and filters on a property only some types declare.
4. Create button: none, one per type, or a type picker.
5. `query_scope`, `condition`, `group_by`, `order: manual`, `edit_form`, `detail_view`, `assign`, export, filter controls: which carry over.
6. Store: one query with a type set, or a merge of per-type queries (paging and totals).

## Constraints found in the code

- The list pipeline (`internal/httpapi/list_pipeline.go`) passes one `typeName` through every stage: field gate, `condition:` and `query_scope` narrowing, page scope, free-text ids. The list endpoint, `/_position`, nav counts, dashboard cards, export, gantt and next-action candidates all read through it.
- Search already answers a paged query over several types with a per-type scope map (`search.TypeScope`: its own `store.GraphQuery`, faces and field scope per type). A multi-type list can reuse that shape: one gated query per type, unioned, sorted and paged once.
- An abstract type guarantees a shared property set across its variants. An ad-hoc `[ticket, bug]` set guarantees nothing.

## Options

### A. Abstract type as the list type

`entity_type: isms.task` where `isms.task` is abstract. The list covers every
variant. Columns, sort, filters and `condition:` compile against the abstract
shape, so every name is declared on every row type.

- Pro: small, no new config key, no "property missing on some types" cases.
- Con: only works where the schema author modelled a hierarchy. "Tickets and bugs" needs a schema change.

### B. Explicit type set

`entity_types: [ticket, bug]` (exclusive with `entity_type`). An abstract name
in the set expands to its variants. A column, sort key, filter or filter control
must name a property every type declares with a compatible kind, checked at
load. `condition:` compiles per type. Optional `columns_by_type` as in view
sections.

- Pro: covers the ad-hoc cases and A.
- Con: more load-time rules, and per-type options (forms, scopes) need maps.

### C. Union of existing lists

`sources: [my_tickets, my_bugs]`: each source is a single-type list with its own
filters, `condition:` and `query_scope`. The union list declares the shared
columns and sort.

- Pro: each source keeps every single-type feature unchanged. Mirrors calendar `sources:`.
- Con: two levels of config for one screen. Filter controls across sources are awkward.

## Per-feature questions (any option)

| List key | Proposal |
| --- | --- |
| `columns`, `sort`, `filters`, `filter_controls` | Shared properties only; per-type columns later |
| `condition`, `query_scope` | Per type; a scope name must exist on each type |
| `create_form` | A type picker; one form per type (`create_forms:` map) |
| `edit_form`, `detail_view` | Per type, falling back to each type's default |
| `group_by` | Allowed on a shared property, or a pseudo-key `type` |
| `order: manual`, `assign`, `export_render` | Out of scope for v1 |
| `actions`, `toolbar_actions` | Allowed when the action applies to every type |
| Row type label | Shown by default (as `hide_type: false` in sections) |

## Decision

B was chosen on 2026-12-10, with A as its special case (an abstract name in
`entity_types` expands). After the design review, each type runs the existing
list pipeline on its own and httpapi merges the per-type pages; there are no
store changes. The full plan is in the planning checklist.

## v1 scope decisions

- Shared columns only; `columns_by_type` is a follow-up.
- List page, sidebar link, live updates and a create menu. Dashboard cards, nav status, export, grouping, manual order and the step walk are follow-ups and are refused at load.
