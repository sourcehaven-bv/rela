---
id: RR-LV0YX8H
type: review-response
title: Round may start after expiry or context end
finding: select picks a ready wake over a ready expiry or done case at random.
severity: significant
resolution: The wake case checks the loop context first; expiry and config change cancel that context.
status: addressed
---
