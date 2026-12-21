---
id: RR-CM9T7IV
type: review-response
title: Guard test sinks are incomplete
finding: refuse, Refusal and requestError literals were not sinks; indirection through helper functions and per-function allowlisting can hide a new leak.
severity: minor
resolution: refuse, refusef, Refusal and requestError literals are sinks of TestNoErrorTextOutsideClientErrors; the two Refusal(err) callers are allowlisted with reasons. Helper indirection stays a known limit of a syntactic guard.
status: addressed
---
