---
id: RR-PDL2EHS
type: review-response
title: Dropping a role from entityRoles widens not has_role()
finding: The affordance binding feeds has_role from the same role list. A negated has_role on a role-scoped role turns on when the role is dropped. Keep held roles for has_role and applying roles for grant blocks.
severity: significant
resolution: Held roles stay in the binding for has_role(); only the grant blocks of a role are withheld on a row its condition fails on.
status: addressed
---
