---
id: RR-YAT1EK0
type: review-response
title: 'No test has a role with a conditional read grant'
finding: 'Conditional grants came in from develop after the route was built.'
severity: minor
resolution: 'TestQueryRows_ConditionalGrantHidesRows pins that rows hidden by a condition change neither the answer nor the number of rows the reader may still read.'
status: addressed
---
