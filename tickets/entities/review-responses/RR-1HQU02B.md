---
id: RR-1HQU02B
type: review-response
title: 'Code review: deleting the last face and relating to it leaves a dangling relation'
finding: A selection that deletes the last face of an entity and also adds a relation to that entity passed all checks. The relation was then stored without a target.
severity: critical
resolution: Plan and Apply both refuse a relation to an entity whose last readable face goes. Tested in TestApply_LastFace.
status: addressed
---
