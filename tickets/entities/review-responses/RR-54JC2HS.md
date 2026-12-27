---
id: RR-54JC2HS
type: review-response
title: The stored-number lookup sees one date instead of the whole period
finding: 'The format may hold date parts finer than reset, such as a year with reset: never. The counter covers the whole period, but the lookup of stored numbers matches only the text of one date. The migration step can then write a duplicate, and a store without counters restarts at 1 every year.'
severity: significant
resolution: The schema load refuses a date part that the reset period does not cover, so the text is the same within a period. Allowing it later stays possible.
status: addressed
---
