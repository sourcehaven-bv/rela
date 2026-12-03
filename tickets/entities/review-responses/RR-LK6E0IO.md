---
id: RR-LK6E0IO
type: review-response
title: Stored duplicate keys block row ops
finding: Hand-edited duplicate keys make every op fail validation.
severity: minor
reason: fs hand edits only; the 422 names the repeated key; repair is a whole-value write.
status: deferred
---
