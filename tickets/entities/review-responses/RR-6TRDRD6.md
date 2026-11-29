---
id: RR-6TRDRD6
type: review-response
title: Shape hash and compare miss row fields
finding: propertyShape and comparePropertyShape ignore rows, so breaking row changes pass the migration gate.
severity: significant
resolution: 'Plan: Rows in PropertyShape (only when set); field removal/type change/lower max are migration tier; added optional field additive; no row migration steps in v1.'
status: addressed
---
