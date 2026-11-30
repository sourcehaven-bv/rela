---
id: RR-D1AVYIS
type: review-response
title: Late 401 starts a second refresh
finding: A 401 for an old token forced another refresh.
severity: nit
resolution: onUnauthorized skips refresh when the token changed since the request; test added.
status: addressed
---
