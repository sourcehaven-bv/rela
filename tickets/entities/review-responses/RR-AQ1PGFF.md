---
id: RR-AQ1PGFF
type: review-response
title: Warning per grant on a cached store error
finding: During a store outage every grant that counts edges logs a warning
severity: minor
reason: The predicate engine flattens host errors to text, so the resolver cannot tell a cached count error apart; needs a predicate change. Only noise during an outage.
status: deferred
---

**Finding:** During a store outage every grant that counts edges logs a warning
per row.
