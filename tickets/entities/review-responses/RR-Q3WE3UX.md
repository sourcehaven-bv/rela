---
id: RR-Q3WE3UX
type: review-response
title: Time values not normalised
finding: A time.Time against a date string would always differ.
severity: minor
reason: Dates are stored as strings on every write path; no time.Time reaches Properties.
status: wont-fix
---
