---
id: RR-JBAGBW2
type: review-response
title: Held field base and token disagree on whole-list fallback
finding: A held rows field's base is the sent list but its token is the server's; a later whole-list fallback would pass the precondition and drop other rows.
severity: minor
reason: The fallback only happens for a row without a valid key; RowsWidget keys every row it adds and loaded rows carry server keys, so the held-field path cannot reach it from the form. Revisit if another writer feeds keyless rows into the form.
status: deferred
---
