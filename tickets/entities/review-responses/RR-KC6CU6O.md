---
id: RR-KC6CU6O
type: review-response
title: Cost scales with target types
finding: An untyped union hop issues one gated store query per target type and counts one relation leaf per type against store.MaxCondRelations. A union wider than the limit declines LowerCondition.
severity: minor
resolution: 'Accepted: cost is bounded by the schema''s declared target types and not by rows. Documented in the ExpandTraversal godoc and the schema guide.'
status: addressed
---

## Finding

An untyped union hop issues one gated store query per target type, and counts
one relation leaf per type against store.MaxCondRelations. A union wider than
the limit declines LowerCondition; MCP list_entities, which has no Go path, then
reports 'too large'.
