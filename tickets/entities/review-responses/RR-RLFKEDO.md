---
id: RR-RLFKEDO
type: review-response
title: Field verdicts computed three times per PUT
finding: withoutUnchanged asks the redactor directly, through redactEntityFields and through renderObject. A related() condition in a grant can repeat store queries.
severity: nit
resolution: The grant traversals are answered in one batch with visibility.PrimeTraversals.
status: addressed
---
