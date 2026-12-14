---
id: RR-612CUE8
type: review-response
title: A copy accepts a source of another type and skips its guard
finding: The caller picks source_id and nothing compared its type with the copy's from type. Guard rules do not apply to another type so the copy went ahead. Present since TKT-45B6U09.
severity: critical
resolution: planCopy refuses such a source as missing and CheckGuard reports a rule that does not apply as not run. TestCopyChecks_SourceOfAnotherType.
status: addressed
---
