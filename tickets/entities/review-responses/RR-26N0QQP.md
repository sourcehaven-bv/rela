---
id: RR-26N0QQP
type: review-response
title: Permanent refusal of a from-subject create stalls the run
finding: 'With from: subject a row-dependent grant or a full max_outgoing on the subject can refuse the create on every retry; the run then retries with backoff.'
severity: significant
resolution: Documented in the flows guide as the existing behaviour for every refused output (the worker test's refused flow pins it); the plan's threat model states it.
status: addressed
---
