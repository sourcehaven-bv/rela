---
id: RR-AUQFB2U
type: review-response
title: Bad expiry refuses a completion that was applied
finding: CompleteOps refused the result of an apply that already happened, so the op could be applied twice.
severity: significant
resolution: CompleteOps cuts or ignores an unusable expiry; RejectOps refuses it; test DecisionChecksExpiry.
status: addressed
---
