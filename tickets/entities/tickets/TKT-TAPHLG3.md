---
id: TKT-TAPHLG3
type: ticket
title: Relation param for named queries
kind: enhancement
priority: medium
effort: s
started: "2026-12-16"
completed: "2026-12-16"
status: done
---

## Description

A named query can narrow its rows to one context item through an anchor (`via`
and `context`). A read takes one anchor. A UI that shows the tasks of one topic
and also filters them on the person responsible needs a second narrowing by
relation. The relation filter of a list (`filter[<relation>]`) does not fit: it
takes its direction from a list or board of the same type, matches nothing
without one, is refused on several types, and compares an unknown id with
titles.

Add a param kind `relation` to named queries. The request names related items by
id. rela keeps the rows that are linked to at least one of them.

## Design

Config, in `app.yaml`:

```yaml
queries:
  taken:
    entity_types: [taak]
    params:
      verantwoordelijke: {relation: verantwoordelijk_voor, direction: incoming}
    anchors: [{relation: bestaat_uit, direction: incoming}]
```

- `direction` is the side of the row, as on an anchor. `incoming` means the
relation points to the row. It may be left out when every type of the query is
on one side of the relation only; load then fills it in, as for anchors.
- A param sets exactly one of `property`, `mark`, `query_scope` and
`relation`. `direction` is only allowed with `relation`. Load settles the
direction for all types of the query, as for anchors, so a read never guesses it
from the first type.
- Load refuses an unknown relation, a direction other than `incoming` or
`outgoing`, a relation that has no side on the given direction for one of the
query's types, and a relation that fits both ways for a type without a
direction. These are the checks of an anchor.

Request: `p.<name>=<id>[,<id>…]`. The parameter may also repeat. Empty values
are left out; a param without any id does not narrow the read, as for the other
param kinds.

Read:

- rela reads each given item through the gated read of an anchor context. The
item must be of a type on the other side of the relation.
- For each item it finds the linked rows the way an anchor does
(`anchorReach`). The rows of several ids are joined. Each relation param narrows
the read, and so does the anchor: a row stays when it is in every set.
- rela resolves the relation params once per request, in the handler, into a
set of row ids. The read uses the same narrowing as an anchor (`reach`), so it
works the same on the typed read, a grouped read and each type of
`/_queries/{id}/rows`. A param with ids always gives a set, possibly empty; an
empty set means no rows, never "not narrowed".
- A relation param also narrows a page tab scope. Only the anchor or the tab
supplies the order of a relation.
- A hidden, missing, malformed or wrong-type id adds no rows. That is not a
404, because the reader chose a filter value, not a page. Titles are never
compared.
- It works on `GET /api/v1/_queries/{id}/rows` (one type or several) and on
`GET /api/v1/{plural}?query_id=`. On the typed read it also works for a grouped
read and a live subscription, which replays the same read as the subscriber.
- A read with a relation param never uses the store path, as a read with an
anchor.
- On the typed read the relation order of an anchor still applies to the rows
that are left.

Limits, checked on the request text before anything is read:

- Values are split on commas and trimmed. Empty pieces are left out, and an
id that repeats in one param counts once. Entity ids hold no commas.
- At most 20 ids in all relation params of one request.
- An id has at most 256 bytes.
- More gives 400 `invalid_query`. The check runs where both routes expand the
query, before any read.

Cost: per id, a gated read for each type on the far side of the relation until
one admits it, then one relation query and one batched gate of the edges.

`pkg/uihost/uiconf` already exposes `QueryParam`; it gains the fields `Relation`
and `Direction`, and `Kind` returns `relation`.

Out of scope: a range param, live updates of `/_queries/{id}/rows` (their own
tickets), and two hops.

## Security requirements

1. The answer is the same for a hidden, a missing, a malformed, a wrong-type
and an unrelated id, byte for byte.
2. A row that the reader may not read is never returned or counted because of
a relation param, on any store backend.
3. An edge counts only when the reader could see it on the item: an incoming
edge from a row the reader may read at that face, an outgoing edge that the
item's face owns. This is the rule of anchors.
4. The number of item reads and relation queries of one request has a fixed
bound that depends only on the request text and the schema.
5. Only declared params are accepted, as before.

## Threat model

Assets: entity data behind the ACL, and server capacity. Actor: a signed-in
person who can craft any path and parameter. The operator is trusted but can
make mistakes. No new write path and no stored data.

| # | Threat | Measure | Test |
| --- | --- | --- | --- |
| 1 | The param tests whether an item exists that the reader may not see. | One gated read per id. Hidden, missing, malformed and wrong-type ids add no rows and give no error. | `TestQueryParam_HiddenRelatedItemEqualsMissing`: hidden, missing, malformed, wrong-type, unrelated, own-type, linked over another relation, and `ID@face` of a hidden face give byte-identical bodies on `/rows` (one and several types) and on the typed read, on the file store, SQLite and PostgreSQL |
| 2 | The item is readable, but a linked row is not; it shows up or counts. | The ids only narrow the gated read of each type, under that type's ACL and grants per row. | `TestQueryParam_RelationCountsReadableRowsOnly`, with a type the reader cannot read and a row hidden by a `when:` grant, on all three backends |
| 3 | The store path ignores the id set and returns every row. | A read with a relation param declines the store path, as a read with an anchor. | `TestQueryParam_RelationNarrowsStoreRead`: the store path serves the read without the param, and not with it |
| 4 | An edge the reader cannot see counts. | `anchorReach` filters incoming edges by the readable source and outgoing edges by the item's face. | `TestQueryParam_RelationCountsReadableRowsOnly`: a param over the anchor's relation gives the rows of the anchor for every role; the edge rules of `anchorReach` are pinned by `TestQueryRows_HiddenLinksDoNotCount` and the page scope tests |
| 5 | A title is matched instead of an id. | Only ids are looked up. | `TestQueryParam_HiddenRelatedItemEqualsMissing`: the titles of a readable and a hidden person match nothing |
| 6 | One request is expensive. | At most 20 ids of at most 256 bytes, else 400, checked before any read. The scan stops at the first id over a limit. | `TestQueryParam_RelationLimits`: at and one above each limit; duplicates count once. `TestRelationParamIDs_StopsAtTheLimit`: an id over a limit before a long tail |
| 6a | A read at an instant (`as_of`) counts an edge as it is now. | The item and its edges are read at the instant of the request, as for an anchor. | `TestQueryParam_RelationAsOf` on SQLite |
| 7 | The refusal of a limit says something about hidden items. | The limits depend on the request text only. | Covered by test 6: the ids in it do not exist |
| 8 | The param combines with the anchor by widening. | Every set narrows; the read keeps rows that are in all of them. | `TestQueryParam_RelationAndAnchorIntersect`, `TestQueryParam_RelationNarrowsATabScope` |
| 9 | A config mistake makes the param match nothing or the wrong side. | Load refuses an unknown relation, a wrong direction, a relation that does not reach every type, and an ambiguous one. | `TestValidateQueries_RelationParam` |
| 9a | A route or a new param kind skips the param, so the read is not narrowed. | `Kind` names each kind explicitly, and an unknown kind is an error on the read. The params are resolved in one function that both routes call. | `TestQueryParam_RelationNarrowsEveryRoute`: the typed read, a grouped read, `/rows` with one type and with several; and ids that all miss give `total: 0` on each |
| 10 | A live frame shows that a hidden item or edge changed. | The live subscription replays the read as the subscriber and sends a frame only when the answer changed. Nothing new: an anchor works the same way. | `TestLiveQuery_RelationParam`: a visible edge added and removed sends a frame; a hidden one does not |

Remaining risks:

- A live subscription with a relation param is not counted as heavy, like an
anchor. A typed read without a param that rela judges in Go costs more and is
not heavy either.
- A hidden item that exists costs one more store read than a missing one, as
for an anchor context. The answer is the same.
- On the typed read, `p.<name>` without `query_id` is ignored, as before. This
is not an ACL matter; refusing it would change an existing answer.
- A world applies to the reads of the items through the gated read, as for an
anchor context.

## Acceptance

- The tests above pass.
- Existing query, list and anchor tests pass unchanged.
- `docs/data-entry.md` and the data entry guide describe the param kind and
its limits. The API snapshot is updated if the config DTO changes.

## Design review

Reviewed on 2026-12-16, before any code was written. The review found no ACL
bypass while the ids only narrow the gated read. It found paths that could leave
the param unapplied, and an empty set that would read as "not narrowed". The
design now resolves the params once into the `reach` of the read, gives an empty
set for ids that all miss, names every param kind explicitly, settles the
direction at load, counts the limits after splitting and trimming, and adds
tests for every route, `as_of` and live. The notes on cost and the remaining
risks were corrected.

## Code review

An independent review on 2026-12-16 found no data leak and no route that skips
the param. It found that the id limit ran only after the whole value was split,
so a long value cost seconds of CPU; the scan now stops at the first id over a
limit. Its other findings, on tests, the read order, docs and comments, are in
the review responses. All are addressed.

A recheck of the fixes on the same day found nothing that must change. Its small
points were fixed: paging is checked before the items are read on the rows
route, a read refuses an anchor or param without a direction instead of guessing
it, the limit test checks the early stop directly, and the guide, a comment and
requirement 4 were corrected.
