---
id: RR-N3W51M1
type: review-response
title: A where clause on a roll-up never counts an edge
finding: 'The value is computed on read, so max: 0 passed.'
severity: minor
resolution: CheckRules refuses a roll-up in where. TestCheckRules_RelationWhere.
status: addressed
---
