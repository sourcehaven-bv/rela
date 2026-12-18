---
id: RR-TOSNFRV
type: review-response
title: A proposed id controls the numbering of live creates
finding: A type with manual ids accepts an id in another type's numbered series. The reservation made live creates skip to it before any review, and an extreme number made them fail.
severity: significant
resolution: 'Only ids that rela generated are reserved (Op.Generated, set by Plan). Reserved numbers have at most 18 digits in both backends. Tests: TestPlan_ChosenIDIsNotReserved, conformance test ReservedIDs.'
status: addressed
---
