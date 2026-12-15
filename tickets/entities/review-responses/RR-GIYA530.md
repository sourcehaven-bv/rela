---
id: RR-GIYA530
type: review-response
title: An empty value switches off an or whose other side is true
finding: 'An ordered comparison on an absent value stops the whole when_condition, which read as: the rule does not apply.'
severity: significant
resolution: CheckGuard reports the rule as not run when the condition also reads a property that is set. TestCheckGuard_RuleNotDecided.
status: addressed
---
