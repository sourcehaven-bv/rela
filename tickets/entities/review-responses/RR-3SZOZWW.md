---
id: RR-3SZOZWW
type: review-response
title: No query test went through the router with an ACL
finding: The tests covered only the expansion of parameters.
severity: significant
resolution: namedquery_acl_test.go covers rows, totals, hidden contexts and hidden properties under an ACL. This also found that a blank query_id returned the plain list; it now gives 400.
status: addressed
---
