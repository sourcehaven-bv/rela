---
id: RR-QYLQ9B5
type: review-response
title: Test plan targets the dropped union
finding: RunGraphDifferential union work no longer applies.
severity: minor
resolution: 'httpapi differential test: merged result equals the all-Go result for all-lowered, mixed and none-lowered parts, ties and empty types. Budget test: calls 2N at 10 and 50 rows; rows flat at 100 vs 1000 entities.'
status: addressed
---
