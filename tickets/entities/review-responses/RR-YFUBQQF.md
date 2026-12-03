---
id: RR-YFUBQQF
type: review-response
title: 429 does not say which cap was hit
finding: One too_many_subscriptions message for both identity caps.
severity: significant
resolution: replace returns a liveCap; the PUT answers too_many_subscriptions or too_many_gantts. Tests assert the code.
status: addressed
---
