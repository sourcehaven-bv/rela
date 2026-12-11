---
id: RR-N3XBS2F
type: review-response
title: Per-type condition id usable for another type
finding: GET /api/v1/bug?list_id=inbox:ticket applied the ticket condition to bug rows.
severity: minor
resolution: requestViewCondition takes the type being read and refuses a per-type id composed for another type. TestMultiTypeList_ConditionIDForAnotherType.
status: addressed
---
