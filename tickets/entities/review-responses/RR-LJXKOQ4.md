---
id: RR-LJXKOQ4
type: review-response
title: NilOrderedIsFalse now also covers datetime
finding: date and datetime share DateType.
severity: minor
resolution: Docs say date or datetime; evaluator test pins an unset datetime < now() as false.
status: addressed
---
