---
id: RR-3PR8VZ4
type: review-response
title: 'The load checks for a relation default are incomplete'
finding: 'An incoming relation without `direction:`, the same relation on two fields, and an id with a face were not refused.'
severity: minor
resolution: '`checkRelationDefaults` refuses all three. The web form ignores a default on an edit form, as for a property field.'
status: addressed
---
