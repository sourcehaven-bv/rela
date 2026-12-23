---
id: RR-26WY3P2
type: review-response
title: Refusal on fs and memory depends on the data
finding: RollupGeneric refuses only when a related row exists, because it runs the condition then.
severity: minor
reason: Without related rows no condition is evaluated, so nothing can be cut off. The RowCondition doc no longer says that every backend refuses up front.
status: wont-fix
---
