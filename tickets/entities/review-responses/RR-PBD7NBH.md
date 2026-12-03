---
id: RR-PBD7NBH
type: review-response
title: has_relation/count_relations still per row
finding: Prime covered related() only; has_relation and count_relations called OutgoingCounts per row.
severity: significant
resolution: 'Added BatchGraphLookup.OutgoingCountsBatch (one RelationQuery.EntityIDs query per type) and primed counts; test when: uses has_relation.'
status: addressed
---
