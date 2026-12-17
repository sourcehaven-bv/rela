---
id: RR-PV2Q52C
type: review-response
title: 'Code: build the error prefix once'
finding: The colour error formats its own prefix instead of sharing the group_by prefix.
severity: minor
resolution: validateListGroupColors builds the same prefix variable as validateListGroupBy.
status: addressed
---
