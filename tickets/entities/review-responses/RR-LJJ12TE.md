---
id: RR-LJJ12TE
type: review-response
title: 'Design: assign_sequence defines neither the period nor a useful order'
finding: The plan did not say which year an old row belongs to, and order by id means nothing for random ids.
severity: significant
resolution: The step takes a date_property, orders by that date and then id, updates the counter per batch and evaluates computed properties.
status: addressed
---
