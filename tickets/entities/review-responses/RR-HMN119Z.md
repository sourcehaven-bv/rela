---
id: RR-HMN119Z
type: review-response
title: 'Design: grant paths rely on handler checks; restore race'
finding: The body check ran only on FieldGated handles; restore judged against a row read earlier.
severity: minor
resolution: The manager now asks CheckContentWrite on grant writes (recheck) as well as on field-gated handles, against the row each attempt reads, so restore and PATCH are judged at the write.
status: addressed
---
