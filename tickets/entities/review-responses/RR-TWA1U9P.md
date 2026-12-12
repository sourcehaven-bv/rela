---
id: RR-TWA1U9P
type: review-response
title: Ungated role relation could be listed in relation_writes
finding: A role_relations entry without requires_permission may carry a relation_grants entry, so relation_writes could list it and a ceilinged client could write role-conferring edges. Found by both reviewers; confirmed with a probe test.
severity: critical
resolution: validateCeilingRelationWrites refuses any role_relations key, the membership relation and inherit_roles_through relations directly (confersRoles). Load-error tests cover gated, ungated, membership, inherited and scope-grant cases. Docs corrected.
status: addressed
---
