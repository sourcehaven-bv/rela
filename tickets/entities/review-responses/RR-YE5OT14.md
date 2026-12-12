---
id: RR-YE5OT14
type: review-response
title: Batch must validate every probe like the single method
finding: pgstore MatchingFaces calls checkGraphQueryScope and sqlitestore calls CheckEndpointShape. If the batch skips them it accepts a query the single method refuses.
severity: significant
resolution: 'Plan: validate every probe before rendering; any invalid probe fails the whole call with the single method''s error.'
status: addressed
---
