---
id: RR-3HHQ6C0
type: review-response
title: 'Code review: three tests cannot fail'
finding: TestApply_ConcurrentSelections, TestApply_JointRefusals and TestApply_LargestSelection accepted results that they should refuse.
severity: minor
resolution: The concurrent test requires exactly one success on stores with rollback, the refusal test checks the change and the reason, and the largest selection mixes creates and chained patches.
status: addressed
---
