---
id: RR-5EIFCF4
type: review-response
title: Go-path fold has no worst-case bound
finding: A non-count summary or relation key folds every row of the type with no cap on rows, so the worst-case time was unbounded and untested.
severity: significant
resolution: Above maxGroupFoldRows (20000) rows the read is a 422 group_too_large before redaction or fold; TestListGroups_FoldIsCappedAtMaxGroupFoldRows. The header scan before it is the existing Go-path debt (TKT-5SXPBL1), stated as residual risk in the plan and PR.
status: addressed
---
