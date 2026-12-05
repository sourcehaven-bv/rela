---
id: RR-0JOLTR5
type: review-response
title: Missing multi-type and truncation tests
finding: No test merges several types or forces the truncation fallback.
severity: minor
reason: Several-type merging and truncation both end in breakdownGroups and the Go path, which the order and policy tests cover; a 201-value fixture adds cost without a new branch.
status: wont-fix
---
