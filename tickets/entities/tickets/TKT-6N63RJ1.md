---
id: TKT-6N63RJ1
type: ticket
title: Named queries over several entity types
kind: enhancement
priority: medium
effort: l
status: planning
---

## Description

A named query reads one entity type. A person's open tasks can be of five types,
so a UI now needs five queries and five tables, each with its own order and
total.

Let a query name several types (`entity_types:`), and add one read that returns
its rows as one ordered, paged list: `GET /api/v1/_queries/{id}/rows`.

Out of scope, each with its own ticket: groups over several types, live updates
of the new route, params over a relation or a date range, marks per row, and
trees. The new route refuses their parameters.

## Design

Config:

- A query has exactly one of `entity_type` and `entity_types`. An abstract type
stands for its variants, as on a list. Duplicates after expansion are refused.
One remaining type reads as `entity_type`. At most 20 types.
- Every filter, param, facet and sort property is declared alike on every type
(the check of lists with several types). Roll-ups are refused.
- `where` and each mark compile for every type. A query scope exists on every
type. An anchor's relation allows every type on the row side, in one direction.

Read:

- The route serves every query that returns rows. With one type it answers as
`GET /{plural}?query_id=`. With several it expands the query for each type, runs
the single-type read and merges the rows (TKT-65XPRD8).
- It accepts `page`, `per_page`, `sort`, `p.<param>`, `q`, `world`, `as_of`, `via`,
`context`, `include`, `field_verdicts` and `comment_counts`, and refuses any
other parameter with 400.
- `via` and `context` give the ids of the related rows. The read is narrowed to
those ids and then does not use the store path.
- Limits: `page` × `per_page` × number of types is at most 10,000 rows (400). A
read that has to judge rows in Go reads at most 20,000 readable rows, all types
together (422). The limit applies while reading, before any condition runs.
- A query's own `sort` on a property that is hidden from the reader is dropped
for all types. The order is then by id, and `meta.sort_ignored` names the
property. This also applies to `GET /{plural}?query_id=`, which now gives 400. A
sort the reader asks for still gives 400, and so does a fixed filter on a hidden
property, because dropping it would show more rows.
- `GET /{plural}?query_id=` answers 404 for a query with several types.

## Security requirements

1. The read gives no row, value, total or order that separate reads of the types
would not give the same person.
2. A hidden, missing or wrong-type `context` gives one and the same answer.
3. Every request parameter is declared by the query or listed above; the rest is
refused.
4. One request has a fixed upper bound on rows read and returned.

A query is presentation, not access control. Anyone who may read a type can also
read it without the query.

## Threat model

Assets: entity data behind the ACL, and server capacity. Actor: a signed-in
person who can craft any path and parameter. The config comes from the operator,
who is trusted but can make mistakes. No new write path and no new stored data.

| # | Threat | Measure | Test |
| --- | --- | --- | --- |
| 1 | The total or order shows that a type the reader may not read has rows. | Each type is read under its own ACL. A denied type adds no rows, no total and no error. | `TestQueryRows_DeniedTypeAddsNothing`: same body as without rows of that type |
| 2 | A grant per row applies to one type and is skipped for another. | The single-type read runs unchanged per type. There is no merged store query. | `TestQueryRows_MatchesPerTypeReads`, for several roles |
| 3 | A sort or filter reveals a property that is hidden on one type only. | The field gate runs per type; one refusal refuses the read. | `TestQueryRows_FieldHiddenOnOneType`, for `sort` and a param |
| 4 | The dropped sort reveals the hidden value. | The order is by id. The choice depends on the field rule, not on the value. | `TestQueryRows_HiddenDefaultSortFallsBackToID`: changing the value does not change the body |
| 5 | `context` is used to test whether an item exists. | One gated read, one 404 body. | `TestQueryRows_HiddenContextIsIndistinguishable` |
| 6 | The anchor is readable but a related row is not, or the store path ignores the anchor. | The ids only narrow the gated read of each type. A read with an id set never uses the store path. | `TestQueryRows_AnchorCountsReadableRowsOnly`, with a query the store path could serve |
| 7 | `include` returns a hidden row. | Includes pass the ACL, as on a list read. | `TestQueryRows_IncludeHidesRows` |
| 8 | A condition that did not compile for one type lets its rows through. | The read fails for the whole query. | `TestQueryRows_UncompiledConditionFails` |
| 9 | `world` or `as_of` applies to one type only, or not at all. | The route is declared for both, and each per-type read takes them from the request. | `TestQueryRows_UnderAWorld`, `TestQueryRows_AsOf` |
| 10 | One request is expensive. | The limits above. | `TestQueryRows_Limits`: each limit, at and one above |
| 11 | An undeclared parameter widens or changes the selection. | Refused with 400. | `TestQueryRows_RefusesUndeclared` |
| 12 | An operator shows rows selected by a property that some readers cannot see, without knowing. | The visibility warnings at load also cover the filters, sort, params and facets of queries. | `TestFieldUses_CoversQueries` |

Remaining risks:

- The names in `meta.sort_ignored` and in errors are configuration, which rela
does not treat as secret.
- A read that is too large gives 422. This tells the reader that they can read
more than 20,000 rows, which the total of a list read also shows.

## Acceptance

- The tests above pass on the file store. The ACL tests also pass on PostgreSQL
and SQLite.
- Existing list and query tests pass unchanged, except for the dropped sort.
- The data entry guide describes `entity_types`, the route, its limits and
`meta.sort_ignored`.
- `pkg/uihost/uiconf` lets rela-sail read the types of a query.
