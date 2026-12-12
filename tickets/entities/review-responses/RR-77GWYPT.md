---
id: RR-77GWYPT
type: review-response
title: relation_writes has no per-verb control
finding: One list covers create, update and delete. The plan does not say how an operator lets an agent create an assignment but not delete one.
severity: significant
resolution: 'Plan and docs state that verbs are narrowed with per-verb relation_grants permissions plus the ceiling''s permissions axis. Test: deny_permissions on the delete permission blocks the edge delete while create passes.'
status: addressed
---
