---
id: RR-F0G06J4
type: review-response
title: 'The id limit runs after the whole value is split'
finding: 'The limit is checked after splitting the whole value, with a quadratic duplicate check, so a long value costs seconds of CPU.'
severity: critical
resolution: 'The scan stops at the first id over a limit, and a map finds duplicates. TestQueryParam_RelationLimitsStopEarly sends 100,000 ids.'
status: addressed
---
