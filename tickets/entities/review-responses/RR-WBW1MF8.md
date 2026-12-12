---
id: RR-WBW1MF8
type: review-response
title: Batch error hides globally granted types
finding: A failed MatchingFacesBatch dropped every type, including types with a fixed verdict that needed no query.
severity: significant
resolution: acl.ReadableFacesByType returns the answered types with the error; callers drop only unanswered types (TestReadableFacesByType_FailedBatchKeepsFixedTypes, visibilitytest testFilterGateError via the batch path).
status: addressed
---
