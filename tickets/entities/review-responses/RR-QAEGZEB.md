---
id: RR-QAEGZEB
type: review-response
title: Date cell can shift by a day
finding: canonicalCell formatted date cells in UTC, so local midnight east of UTC became the day before.
severity: minor
resolution: Date cells format in their own location; only datetime uses UTC. Test with a +01:00 midnight.
status: addressed
---
