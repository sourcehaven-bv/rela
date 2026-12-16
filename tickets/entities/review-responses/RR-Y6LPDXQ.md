---
id: RR-Y6LPDXQ
type: review-response
title: The manager handle for the apply was not named
finding: A plain manager skips the field gate, and the planning handle records no refusals.
severity: significant
resolution: 'Design: Apply uses FieldGated with the row ref edge gate. Tests assert one denied-write record per refusal.'
status: addressed
---
