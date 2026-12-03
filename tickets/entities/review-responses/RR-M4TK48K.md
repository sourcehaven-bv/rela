---
id: RR-M4TK48K
type: review-response
title: Read-only downgrade not covered
finding: No test for the read-only reason on list rows.
severity: minor
resolution: 'Deferred: list rows reuse computeTransitions unchanged from GET, where it is tested.'
reason: List rows reuse computeTransitions unchanged from GET, where the read-only downgrade is tested.
status: deferred
---
