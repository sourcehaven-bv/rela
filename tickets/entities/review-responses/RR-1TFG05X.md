---
id: RR-1TFG05X
type: review-response
title: Denial reason should name relation_writes
finding: When an edge is listed but the user lacks the relation grant's permission, the denial names the source-type ceiling only. An operator cannot tell the opening was considered.
severity: nit
resolution: explainRelationDenial adds that the ceiling lists the relation type but no role grants the permission.
status: addressed
---
