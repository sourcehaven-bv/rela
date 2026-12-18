---
id: RR-TPOFEJT
type: review-response
title: 'The items are read before the cheap checks'
finding: 'The items of the param are read before paging and the relation context are checked.'
severity: minor
resolution: 'The items are read after the query is expanded and paging is checked, on both routes. They are still read before the grouping and the page tab scope are checked; the answer is the same either way.'
status: addressed
---
