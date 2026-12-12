---
id: RR-WY1DMNY
type: review-response
title: Field verdicts resolved twice on PATCH
finding: The PATCH resolves verdicts for the property check and again for the body.
severity: minor
reason: Resolution is cheap and per request. Sharing it would widen validateFieldWrite's signature for every caller.
status: wont-fix
---
