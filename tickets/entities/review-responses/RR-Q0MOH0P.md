---
id: RR-Q0MOH0P
type: review-response
title: Untyped when exclusion not mirrored at runtime
finding: 'Load check skipped a type a when: clause excluded before compiling conditions; at runtime compileRuleConditions compiled them for every candidate type and abandoned the rule.'
severity: critical
resolution: whenExcludes is the one decision; CheckRules and filterCandidates both use it. TestCheckRule_WhenExclusionMatchesLoadCheck.
status: addressed
---
