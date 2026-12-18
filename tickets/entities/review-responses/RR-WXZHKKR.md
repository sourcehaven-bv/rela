---
id: RR-WXZHKKR
type: review-response
title: Two definitions of the row a create stores
finding: The web API judges the ValidateCreate row (dry-run id, row keys, hard validation), the manager judges newRow (opts.ID). A computed value reading entity.id could differ.
severity: minor
reason: Computed values that read the id are not used by any shipped rule; the id is cleared before judging. Folding both into one exported constructor touches the form dry run and is left for a follow-up.
status: deferred
---
