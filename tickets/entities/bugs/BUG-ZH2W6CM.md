---
id: BUG-ZH2W6CM
type: bug
title: 'Page links drop the filter and sort of the request'
description: 'The Link header of a list response keeps only page and per_page. A client that follows rel=next gets rows without the filter, sort, list, world or instant of its request.'
priority: medium
effort: s
why1: 'addPaginationLinks built each address from the plural of the type, page and per_page only.'
why2: 'Its request argument was unused, so nothing showed that the query was missing.'
why3: 'The tests checked that the header has the right relations, not where a link leads.'
why4: 'The web client pages with its own parameters and does not read the header, so nobody saw the fault.'
why5: 'A route that delegated to the type read could not say which address the client had asked.'
prevention: 'A test follows rel=next on each paged list route and compares the answer with page 2.'
started: "2026-12-14"
completed: "2026-12-14"
status: done
---

## Description

`GET /api/v1/{type}` and `GET /api/v1/_lists/{id}/rows` return a `Link` header
whose addresses carry only `page` and `per_page`. The other parameters are gone,
so the next page is a page of another selection. The ACL still applies to it.

## Fix

Each link repeats the path and the query of the request. A header over 2 KB is
left out, because a proxy can refuse it. Fixed in TKT-6N63RJ1.

Found in the review of TKT-6N63RJ1.
