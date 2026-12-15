---
id: RR-GVZV723
type: review-response
title: A row op and an unset of one property lost the row op
finding: On a second patch the conflict was not reported.
severity: minor
resolution: 'The unset names take part in resolving row ops. Test: TestPlan_RowOps.'
status: addressed
---
