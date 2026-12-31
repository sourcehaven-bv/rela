---
id: RR-CANKBV8
type: review-response
title: changedKeys omits assign_sequence
finding: A later split that selects on the number or on a computed property would pick other rows on apply than in the dry run.
severity: minor
resolution: The step now counts as changing every property of its type.
status: addressed
---
