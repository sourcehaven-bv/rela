---
id: RR-DXTK434
type: review-response
title: This week uses the UTC date
finding: weekStart(new Date()) picks the UTC date, not the user's.
severity: minor
resolution: localToday() builds the user's calendar date.
status: addressed
---
