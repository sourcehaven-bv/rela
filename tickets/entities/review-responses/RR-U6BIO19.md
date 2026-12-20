---
id: RR-U6BIO19
type: review-response
title: Differential test lacks odd stored shapes
finding: pushdownApp seeds only canonical dates, absent and null.
severity: minor
resolution: New TestListPushdown_DateRangeMatchesGoPath seeds time.Time, timestamps, invalid day, TBD, empty, number, bool, list and null; it fails with the old Go-path reading.
status: addressed
---
