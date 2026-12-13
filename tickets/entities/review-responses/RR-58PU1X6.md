---
id: RR-58PU1X6
type: review-response
title: CreateLinked refuses an edge from a new entity of a conditional type
finding: Without a source id the facts read as a store failure, so allowsEdge refuses.
severity: significant
resolution: A create without a source id has no row to judge and follows the create grant. TestRowGrants_LinkFromANewEntity.
status: addressed
---
