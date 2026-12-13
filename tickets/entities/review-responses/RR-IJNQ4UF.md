---
id: RR-IJNQ4UF
type: review-response
title: Plan accepted an id of another type
finding: A create with the id of a stored entity of another type was planned, while the live create fails. A delete that a channel blocks is planned too.
severity: minor
resolution: 'The type is compared. The channel guard is left to the apply and documented. Test: TestPlan_TypeMismatch.'
status: addressed
---
