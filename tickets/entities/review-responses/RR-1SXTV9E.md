---
id: RR-1SXTV9E
type: review-response
title: The 403 body told ACL from bound refusals
finding: The body carried err.Error(), and a bound refusal on a join implies an edge the caller cannot see.
severity: minor
resolution: refusedJoin has one fixed body for every cause; TestCalDAV_RefusedJoin checks it names no member.
status: addressed
---
