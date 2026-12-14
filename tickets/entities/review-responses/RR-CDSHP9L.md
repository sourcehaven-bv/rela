---
id: RR-CDSHP9L
type: review-response
title: Contract, id order and SQL status lists
finding: The Store docs missed the new errors, pg checked caps before the id, and the SQL repeated the status lists.
severity: minor
resolution: Documented per method; pg reports a taken id first; the SQL takes its lists from Status.Live and Status.Undecided.
status: addressed
---
