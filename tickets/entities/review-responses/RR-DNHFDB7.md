---
id: RR-DNHFDB7
type: review-response
title: A dependent op can land on an entity of someone else
finding: When a live create took the planned id, a relate or patch of the same changeset would apply to the other entity.
severity: significant
resolution: Plan records the creates an op needs, and live creates skip reserved ids. Requirement 4 of TKT-A00VEE0.
status: addressed
---
