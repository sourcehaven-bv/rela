---
id: RR-K8WWQ53
type: review-response
title: A visible condition of more than five hops now removes the roll-up
finding: The shape check also limits nesting, so a longer condition is refused where SQL answered before.
severity: minor
reason: The reference and field-scoped search refuse the same condition. The value is withheld and a warning logged, so it fails closed.
status: wont-fix
---
