---
id: TKT-OBC57KU
type: ticket
title: Decision routes for changesets
kind: enhancement
priority: high
effort: m
status: backlog
---

## Description

Split from TKT-45J3MAF. Routes to check, preview a delete, edit an op, resolve a
conflict, accept a selection, reject ops and close a changeset. The design is in
the plan of TKT-45J3MAF (sections 3 and 4) and takes over every requirement that
ticket lists for these routes.

Accepting must not ship before a release that contains TKT-OS513VI: hold the
merge until such a release tag exists.

## Takes over from TKT-45J3MAF

The reviewer list and show routes move here, with the review permission (open question 1 of the TKT-45J3MAF design). The design review of TKT-45J3MAF requires:

- Op visibility reuses `proposals.Ends` and `readableRows`. A create that is not `Own` also needs the create rule, and the candidate row must be readable to the reviewer.
- Header batches use the request's world; pin the choice in a test.
- Counts per state are over visible ops only; hidden ops are one number with no state.
- A changeset with no visible op is left out of the list and answers 404 on show. Its note is content.
- `?entity=` matches only visible ops; the cursor is the last returned id. `?status=` is limited to reviewer statuses.
- A page holds at most 50 changesets, and lookups are deduplicated.
- Redaction primes traversals over stored and candidate rows; the show budget test includes a `related()` grant.
- pg summary heads are computed in `Summarize` from link fields kept in the reduced ops, with a summary-version column for older rows.
- Warnings are served only as codes whose path is visible.
- Decide which view a caller who is both proposer and reviewer gets.

## Decision (Jeroen, 2026-12-16)

Reviewing needs the new ACL permission `proposals:review`, plus the usual row rights for each op. Close checks only this permission on the changeset.
