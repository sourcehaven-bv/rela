---
id: RR-3AUBGTE
type: review-response
title: List gate keeps the live rule on as-of reads
finding: gateListQuery and replaceHiddenSort judge as-of list reads by the live rule while search now uses the historical one.
severity: significant
reason: Outside the scope of BUG-BINAR2, which fixes the search edges. The list gate (gateListQuery) and replaceHiddenSort predate it and need their own as-of test fixture with a role_relations role; filed as BUG-9QQQ83Q with both sites and the as-of capable routes.
status: deferred
---
