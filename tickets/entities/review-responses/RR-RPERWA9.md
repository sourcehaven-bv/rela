---
id: RR-RPERWA9
type: review-response
title: A filter on a list of numbers, dates or booleans reads it as empty
finding: filter.Match keeps only string elements of a list, so scores=5 does not match a stored [5] and the guard passes.
severity: significant
resolution: CheckRules refuses such a clause in a rule that a copy guard names. The shared matcher is unchanged.
status: addressed
---
