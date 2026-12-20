---
id: RR-ZKKROKN
type: review-response
title: Equality and range read a time.Time differently
finding: On fs an unquoted date matches a range but not filter[due]=day.
severity: minor
reason: Equality is consistent between paths (both compare text) and unchanged here; aligning it is a separate behaviour change, noted in TKT-YQO6XOC.
status: deferred
---
