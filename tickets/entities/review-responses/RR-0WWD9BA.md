---
id: RR-0WWD9BA
type: review-response
title: onGateErr receives every type's error
finding: gateHeaders passed the joined error for all failed types to each onGateErr call.
severity: minor
resolution: typeFaces wraps the error with the type it reports.
status: addressed
---
