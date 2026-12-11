---
id: RR-PMWP7ZG
type: review-response
title: Free-text q across types missing from threat model
finding: Hits must come from SearchScope with per-type field scopes and be re-gated by ids per part.
severity: minor
resolution: 'Per-type freeTextIDsForType calls keep today''s cap per type and the ByIDs re-gate. Test: term only in a field hidden on bug rows returns no bug rows.'
status: addressed
---
