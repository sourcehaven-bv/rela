---
id: RR-SI7B57D
type: review-response
title: Read time API shape
finding: A sibling lowering function would widen the queryplan API.
severity: minor
resolution: queryplan.Request{Identity, ReadTime} replaces the identity argument; cached lowerings pass zero ReadTime and decline today()/now().
status: addressed
---
