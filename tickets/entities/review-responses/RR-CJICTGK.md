---
id: RR-CJICTGK
type: review-response
title: Outer as_of carries into loopback calls
finding: A UI route called with as_of would pass the past read time to loopback calls without it.
severity: minor
reason: attachAsOf refuses as_of with 422 on any path that cannot serve it, which includes UI MountAPI routes, so such a route never runs with a past read time.
status: wont-fix
---
