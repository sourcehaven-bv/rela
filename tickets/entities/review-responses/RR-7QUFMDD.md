---
id: RR-7QUFMDD
type: review-response
title: An edge that cannot be judged counts toward min when max is set
finding: One count served both bounds, so a dangling or uncheckable target could satisfy min.
severity: significant
resolution: The bounds use separate counts. TestRelationConstraint_UnevaluableTargetNeverHelpsMin.
status: addressed
---
