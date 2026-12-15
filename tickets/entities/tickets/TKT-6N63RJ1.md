---
id: TKT-6N63RJ1
type: ticket
title: Named queries over several entity types
kind: enhancement
priority: medium
effort: l
status: done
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

- Load settles abstract names, the one-type case and the anchor's direction, so
a read does not work them out again. `rela analyze schema` counts every type a
query names as used.

Read:

- The route serves every query that returns rows. It first checks its own list of
parameters: `page`, `per_page`, `sort`, `p.<param>`, `q`, `world`, `as_of`, `via`,
`context`, `include`, `field_verdicts` and `comment_counts`. Any other parameter
gives 400, also one the list read knows, such as `query_mark` or `group_by`.
- A query with one type then goes to the existing read behind
`GET /{plural}?query_id=`, unchanged. That read now also takes `as_of`.
- A query with several types is expanded once. Each type runs the single-type
read with its own compiled condition, and the rows merge (TKT-65XPRD8). Rows have
the same extras as on a list read. There is no `_actions`.
- `via` and `context` are resolved once, to the ids of the related rows. The read
of each type is narrowed to those ids and then does not use the store path. The
order of the relation is not used for several types.
- `sort=title` is allowed for several types only when they declare `title` alike.
- A query's own `sort` is replaced by `id` when it names a property that is hidden
from the reader on one of the types. `meta.sort_ignored` lists the property. This
also applies to `GET /{plural}?query_id=`, which now gives 400. A sort the reader
asks for still gives 400, and so does a fixed filter on a hidden property, because
dropping it would show more rows.
- `GET /{plural}?query_id=` answers 404 for a query with several types.

Limits for a query with several types:

- `page` × `per_page` × number of types is at most 10,000 rows, else 400.
`has_more` and the links stop at that limit.
- When the store cannot select the rows itself, rela reads the rows of a type and
judges them in Go. One request reads at most 20,000 readable rows this way, all
types together, else 422. rela checks this before the condition of that type
runs. Rows count when the ACL lets the reader read them, also when the query would
leave them out in Go. Rows that the store itself removes for a `query_scope` do
not count, because rela never reads them.
- `include` goes at most 3 relations deep (on the new route, for every query).
- `q` has at most 1,000 characters (on the new route, for every query).
- A search has at most 50 different words of at most 1,000 characters, on every
route, backend and caller. A repeated word counts once. On the index of the file
store it also has at most five words with `*` or `?`, of at most 100 characters.
A word with `*` has at most five wildcards, and a word that starts with a wildcard
needs three letters in a row (`?`, `??`, `???` and `*` alone are allowed). More
gives 400, or an error in a script or MCP. No word is left out, because that would
change the result. The limits depend on the search text only, never on the index.
- A request sorts only on the query's facets, its sort properties and `title`. On
every list read a repeated property is left out, because a configured sort can
contain one, and more than 100 properties give 400.
- The `Link` header is left out when it is over 2 KB. `meta` holds the total, the
page and `has_more`.
- A page whose offset does not fit an integer gives 400. The list of remote
conflicts keeps answering an empty page.
- `q` together with `as_of` gives 400 (on the new route, for every query), because
the search would read every row of each type at that moment.

To keep ordinary queries on the store path, a `where` together with a mark offers
a store form when each of them does.

The limits of a search come from a measurement on 20,000 rows of 100 words of real
text, on a busy machine. One word took 2 ms, 50 words 0.25 seconds and one wildcard
word 0.02 to 0.1 seconds. The slowest search found within the limits took about 1.6
seconds. PostgreSQL matches the text as a whole, and its time did not grow with the
number of words.

A request runs its text search once and divides the matches over the types, each
with its own limit of 1,000. With the same rows over 20 types, a read of 20 types
took as long as a read of one type: about 1 second for a slow search and less than
0.1 seconds for one word. PostgreSQL took less than 0.5 seconds for 20 types.

## Security requirements

1. The read gives no row, value, total or order that separate reads of the types
would not give the same person.
2. A hidden, missing or wrong-type `context` gives one and the same answer.
3. Every request parameter is declared by the query or listed above; the rest is
refused. So is a query string that rela cannot parse and a value that is not valid
text.
4. A read over several types has a fixed upper bound on the rows it judges and
returns.

A query is presentation, not access control. Anyone who may read a type can also
read it without the query.

## Threat model

Assets: entity data behind the ACL, and server capacity. Actor: a signed-in
person who can craft any path and parameter. The config comes from the operator,
who is trusted but can make mistakes. No new write path and no new stored data.

| # | Threat | Measure | Test |
| --- | --- | --- | --- |
| 1 | The rows or the total show that a type the reader may not read has rows. | Each type is read under its own ACL. A denied type adds no rows, no total and no error. | `TestQueryRows_DeniedTypeAddsNothing`: a sorted and paged read gives the same body as without rows of that type |
| 2 | A grant per row applies to one type and is skipped for another. | The single-type read runs unchanged per type. There is no merged store query. Only the text search is shared, and it checks each row under the grants of its own type. | `TestQueryRows_MatchesPerTypeReads`, for several roles; `TestQueryRows_ConditionalGrantHidesRows`, for a grant with a `when:` |
| 3 | A sort or filter reveals a property that is hidden on one type only. | The field gate runs per type; one refusal refuses the read. | `TestQueryRows_FieldHiddenOnOneType`, for `sort` and a param |
| 4 | The dropped sort reveals the hidden value. | The order is by id. The choice depends on the field rule, not on the value. | `TestQueryRows_HiddenDefaultSortFallsBackToID`: changing the value does not change the body |
| 5 | `context` is used to test whether an item exists. | One gated read, one 404 body. | `TestQueryRows_HiddenContextIsIndistinguishable` |
| 6 | The anchor is readable but a related row is not, or the store path ignores the anchor. | The ids only narrow the gated read of each type. A read with an id set never uses the store path. | `TestQueryRows_AnchorCountsReadableRowsOnly`, with a query the store path could serve |
| 6a | A 422 tells how many hidden rows are linked to the context. | The limit counts only rows the ACL lets through, never the linked ids. | `TestQueryRows_HiddenLinksDoNotCount`: more hidden links than the limit answer as none |
| 7 | `include` returns a hidden row. | Includes pass the ACL, as on a list read. | `TestQueryRows_IncludeHidesRows` |
| 8 | A condition that did not compile for one type lets its rows through. | The read fails for the whole query. A condition is never looked up for a type the query does not read. | `TestQueryRows_UncompiledConditionFails` |
| 9 | `world` or `as_of` applies to one type only, or not at all. | The route is declared for both, and each per-type read takes them from the request. | `TestQueryRows_UnderAWorld`; `TestQueryRows_AsOf` on SQLite, because the file store has no history |
| 10 | One request is expensive. | The limits above. A request runs one text search, whatever the number of types. Loading the matched rows still grows with the number of types. The number of store calls does not depend on the rows. | `TestQueryRows_Limits`: the limits of the route, at and one above; `TestTerms` and `TestIndex_SearchLimits` for a search, `TestListReads_RefuseAnUnusableQuery` for its 400; `TestListSort_IsBounded`; `TestPagination_RefusesAPageThatOverflows`; `TestTextSearch_RunsOncePerRequest` for 1 and 20 types; `TestQueryRows_StoreCalls` |
| 10a | The refusal of a search tells which words hidden rows hold. | A search is refused on its text only, before the index is read. No cap on the matches comes before the ACL. | `TestSearch_RefusalDoesNotDependOnHiddenRows`: whether a search is refused, and the status, are the same with and without hidden rows, at and over each limit; `TestIndex_SearchLimits`, also on an empty index; `TestIndex_SearchAdmitsEveryHit` |
| 11 | An undeclared parameter widens or changes the selection. | Refused with 400. | `TestQueryRows_RefusesUndeclared`: among others `query_id`, `query_mark`, `list_id`, `scope_page`, `group_by`, `include_content`, `relation` and `filter[...]`, and a malformed query string and invalid text; `TestListReads_RefuseAnUnusableQuery` for every list route |
| 11a | A link to the next page leads to a wider selection. | A link repeats the path and query of the request, or there is no header. | `TestPaginationLinks_KeepTheSelection`, `TestPaginationLinks_LeavesOutALongHeader`, and `TestQueryRows_AsOf` for an instant |
| 12 | An operator shows rows selected by a property that some readers cannot see, without knowing. | The visibility warnings at load also cover queries: filters, sort, params, facets, and the properties `where` and marks read. | `TestFieldUses_CoversQueries` |

Remaining risks:

- The names in `meta.sort_ignored` and in errors are configuration, which rela
does not treat as secret.
- A 422 tells the reader that they can read more than 20,000 rows. The total of a
list read also shows that.
- One query can answer 200 for an administrator and 422 for another role, because
a hidden property can force the read in Go.
- A query with one type has no limit on the rows it judges, as today.
- The links of the context, and the rows an `include` loads, have no limit of
their own, as on a list read.
- `q` finds at most 1,000 rows per type, as today, so the total can be too low.
- A search on the file store keeps a short record of every match in memory, about
1 KB each. There is no cap, because a cap before the ACL would let hidden rows
take the place of visible ones.
- A broad search over a query with many types loads up to 1,000 matched rows
for each type, so it costs more than the same search over one type.

## Acceptance

- The tests above pass on the file store, except `as_of`. The ACL tests also pass
on PostgreSQL and SQLite.
- Existing list and query tests pass unchanged, except for the dropped sort.
- The data entry guide describes `entity_types`, the route, its limits and
`meta.sort_ignored`. It says that a new variant of an abstract type can make a
query invalid.
- The comments on `condition:` in the config no longer call a condition that does
not compile a startup error (issues 455 and 456).
- `pkg/uihost/uiconf` lets rela-sail read the types of a query.

## Design review

Reviewed on 2026-12-14, before any code was written. The review found no data
leak in the design. It corrected the limits (rows per type instead of all at
once, and not the number of linked ids), the order on an anchored read, `as_of`
for one type, and the rule for `sort=title`. All points are in the text above.

## Code review

An independent review on 2026-12-14 found no data leak. Its findings are in the
review responses. A recheck of the fixes on the same day gave six more, a read of
those fixes one, and a second recheck four. Six faults also exist in released
routes and are fixed here: BUG-ZH2W6CM (links), BUG-OO17YTB
(page number), BUG-KEHU9FP (sort), BUG-TYHEMHJ (search), BUG-YSABFZY (hit cap)
and BUG-PNSQUSJ (query string).
