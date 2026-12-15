---
id: RR-DEW7RY0
type: review-response
title: A guard can name a rule that never runs on the source type
finding: 'With the guard-specific startup check removed, an untyped rule whose when: names a property the source type lacks loads and lets every copy through.'
severity: significant
resolution: CheckRules refuses a copy guard that names such a rule. TestCheckRules_GuardRuleThatNeverRuns.
status: addressed
---
