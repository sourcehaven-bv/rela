---
id: RR-KZN5P7S
type: review-response
title: Relation writes use global roles per type and ignore the row
finding: 'authorizeRelationWrite decides from Globals() and FromType. A row-scoped global role with update: authorizes edges from rows where its condition fails.'
severity: significant
resolution: Relation writes judge the stored source row (RowRoles.allowsEdge). TestRowGrants_Relations.
status: addressed
---
