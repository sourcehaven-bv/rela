---
id: RR-GPRKBW4
type: review-response
title: 'Design: Computed values built from the number are not validated'
finding: Validation runs before the number exists, so the final computed value is never checked.
severity: minor
resolution: The plan evaluates and validates again after assignment, and documents that before-save hooks do not see the number.
status: addressed
---
