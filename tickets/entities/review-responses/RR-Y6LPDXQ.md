---
id: RR-Y6LPDXQ
type: review-response
title: The manager handle for the apply was not named
finding: A plain manager skips the field gate, and the planning handle records no refusals.
severity: significant
resolution: 'Design: Apply uses FieldGated with the row ref edge gate. A test asserts one denied-write record per op that the access rules refuse. A refused property leaves a denied-write record too, as on an ordinary write.'
status: addressed
---
