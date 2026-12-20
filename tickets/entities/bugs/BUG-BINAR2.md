---
id: BUG-BINAR2
type: bug
title: 'Search structured filters and sort: match hidden field values'
description: /_search structured terms such as status:value match values of fields the principal cannot see, so a hidden value can be recovered by search.
priority: high
why1: 'handleV1Search and the search scope of _position pass the caller''s query to the search readers without checking the properties its filter terms and sort: name.'
why2: The search query path is shared with operator-authored queries (dashboard cards, nav scopes, next-action) that may compare hidden fields by design, so the parser cannot refuse them.
why3: BUG-WJSYQT gated the list edge (filter[] and sort) but not the other edges that accept a caller-written condition.
why4: Field visibility for caller-written conditions is enforced per edge and nothing lists those edges.
why5: The read-side ACL design gates rows centrally (visibility wrappers) but leaves field checks on caller-written conditions to each edge; the typed gatedSearchQuery and the executeQuery caller allowlist now make a missed edge a failing test.
prevention: Gate every caller-written search term and sort key at the request edge with the list gate's FieldVisibleOnEveryRow check; corpus tests cover /_search and _position on the store and Go paths.
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

## Description

Found while fixing BUG-WJSYQT. `/_search` structured filters (`prop:value`,
`status:value`) and the `sort:` clause evaluate fields the principal cannot see
under `visible:`. Free-text search already searches only visible text
(BUG-IPO4UH), and list `filter[]`, `sort` and `?q=` are gated by BUG-WJSYQT, but
the structured terms and `sort:` of `/_search` are not.

The same raw evaluation reaches `_position?scope=search`. It resolves the scope
through `searchPosition` or, when the store cannot answer the query, through
`executeQueryWith`, so its prev/next neighbours and its total are computed from
a search filtered and sorted on raw values. A guess at a hidden value can be
confirmed by whether an entity is in scope, and the order of prev/next discloses
the hidden sort key.

## Fix

Apply the same field gate as the list path (`FieldVisibleOnEveryRow`) to every
structured term and every `sort:` key before the searcher runs, answering 400
`property_not_visible`. Since #2284, `searchPage` and `searchPosition` in
`internal/httpapi/queryservice.go` first parse the query through
`structuredPlan`. A query the plan accepts (equality filters and sorts on
declared properties) never reaches `executeQueryWith`, and its page,
`meta.total` and position come from the store path. So the gate must sit before
`structuredPlan`, or at one parse point shared by `searchPage`, `searchPosition`
and `executeQueryWith`. It must cover the page, the count and the position
(RR-ZWWATR9). Pin with corpus cases for `/_search` and for
`_position?scope=search`, on both the store path and the Go path.
