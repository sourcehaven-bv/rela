---
id: PLAN-2S9UNQ9
type: planning-checklist
title: 'Planning: Preserve list presentation on named queries and evaluate UI form drafts'
started: "2026-12-17"
completed: "2026-12-17"
status: done
---

## Scope and acceptance

- [x] Use a same-type list for computed groups and private order. Keep query membership independent. Check paging and owner isolation.
- [x] Expose form conditions for scalar draft values. Test typed and quoted values, missing fields and forbidden operations.

## Design review

- [x] Compare the typed query route with ordinary list reads. Passing list_id would select a second condition. Use presentation_list in namedquery.go and consume it only in manual_order.go and listgroups.go.
- [x] Check filtered moves against the expanded query and relation reach. Preserve the precedence of shared relation order.
- [x] Compare the existing predicate lint with Deck. Its stricter typing rejects quoted values. Use a limited expression tree in pkg/uihost/uiconf for the UI and retain existing lint and schema enforcement.
- [x] Bound expression size and accept only permitted properties. Test malformed input and invalid regexes. Reuse the Go standard library.
- [x] Update the query guide. Small enhancement. Reviewed directly against the handlers, tests and Deck examples. Separate research and design commands unavailable.
