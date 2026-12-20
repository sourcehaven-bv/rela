---
id: RR-PNJ1J63
type: review-response
title: now and datetime bounds decline
finding: filter[due][lt]=$now always takes the Go path.
severity: minor
reason: Correct on the Go path; pushing instant bounds needs the queryplan bound rule exposed. Added to TKT-YQO6XOC.
status: deferred
---
