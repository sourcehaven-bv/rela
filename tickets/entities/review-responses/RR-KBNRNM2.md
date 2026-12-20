---
id: RR-KBNRNM2
type: review-response
title: Outcomes lost when a drop fails after creates
finding: If a drop fails after creates ran, Reconcile returns nil and the created-index outcomes are not reported.
severity: minor
reason: 'Unchanged error contract: the next reconcile reports the created indexes as enforced. Not worth widening the return shape for a transient error.'
status: deferred
---
