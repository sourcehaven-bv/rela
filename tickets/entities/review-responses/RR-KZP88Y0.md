---
id: RR-KZP88Y0
type: review-response
title: Eligibility rule duplicated
finding: dateRangePredicate re-implements queryplan's ISO-date check and part of lowerDate.
severity: minor
reason: isoDateProperty is a three-condition check on one PropertyDef; lowerDate takes a predicate.Comparison and its time-of-day rule would also need the Go filter changed. Time-of-day bounds stay on the Go path.
status: wont-fix
---
