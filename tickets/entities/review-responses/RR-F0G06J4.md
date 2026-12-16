---
id: RR-F0G06J4
type: review-response
title: 'The id limit runs after the whole value is split'
finding: 'The limit is checked after splitting the whole value, with a quadratic duplicate check, so a long value costs seconds of CPU.'
severity: critical
resolution: 'The scan stops at the first id over a limit, and a map finds duplicates, so the cost grows linearly with the value up to that id. TestRelationParamIDs_StopsAtTheLimit puts the 21st id and a long id before a long tail and checks the error.'
status: addressed
---
