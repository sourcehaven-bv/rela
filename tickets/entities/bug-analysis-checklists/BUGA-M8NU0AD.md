---
id: BUGA-M8NU0AD
type: bug-analysis-checklist
title: 'Analysis: Search structured filters and sort: match hidden field values'
started: "2026-12-20"
completed: "2026-12-20"
status: done
---

<!-- @managed: agent-workflow v1 -->

## Reproduction

- [x] Bug reproduced locally: `TestSearchFieldGate_HiddenPropertyRejected` and `TestSearchFieldGate_PositionRejected` (internal/httpapi/search_field_gate_test.go) get 200 for every hidden-field query, and 404 vs 200 on `_position` depending on the hidden value.
- [x] Minimal reproduction steps documented: role `viewer` reads ticket with `visible: ticket: [title]`; `GET /api/v1/_search?q=type:ticket status:bravo-secret` returns the ticket whose hidden status is `bravo-secret`; `prop:status>b` and `sort:status` bisect and order by it.
- [x] Environment/conditions noted: any backend; both the store plan (structured query) and the Go path (free text plus terms); `_position?scope={"source":"search",...}` on both.

## Root Cause

- [x] Immediate cause identified (why1): `handleV1Search` and the search scope of `_position` pass the caller's query to `searchPage`, `searchPosition` and `executeQuery` without checking the properties its terms and `sort:` name.
- [x] Contributing factors found (why2-3): the search query path is shared with operator-authored queries (dashboard cards, nav scopes, next-action), which may compare hidden fields by design, so the parser could not refuse them; BUG-WJSYQT gated only the list edge (`filter[]`, `sort`).
- [x] Systemic cause explored (why4-5): field visibility is enforced per edge, and there is no list of edges that accept a caller-written condition; a new edge has to remember the gate.

## Fix Planning

- [x] Fix approach determined: a static gate (`gateSearchQuery`) at the two caller edges, before any read, using `FieldVisibleOnEveryRow` on every type the query can reach; 400 `property_not_visible` like the list gate.
- [x] Regression test planned: the reproduction tests above, plus a control for a role that sees the field.
- [x] Related areas checked for similar issues: only httpapi parses caller search queries (`searchparser.ParseQuery` callers); `group_by` on `/_search` is already gated in searchgroups.go; MCP search takes free text only.
