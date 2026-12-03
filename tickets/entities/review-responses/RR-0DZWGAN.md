---
id: RR-0DZWGAN
type: review-response
title: Truncated groups edge case
finding: A row moving into a group past MaxGroups shows as remove.
severity: nit
reason: 'Behaves as any row leaving the page: remove plus a head with groups_truncated. Covered by the general remove path.'
status: wont-fix
---
