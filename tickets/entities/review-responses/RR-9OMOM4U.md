---
id: RR-9OMOM4U
type: review-response
title: Expire misses wakes after a partial failure
finding: A later type's failure suppressed the wake for types that had dropped rows.
severity: minor
resolution: Each type that dropped rows wakes its topic inside the loop.
status: addressed
---
