---
id: RR-3Y9YGQ5
type: review-response
title: A date variable in a trigger clause on a date list is never bound
finding: matchClause called filter.Match without binding $today, and the list branch hid the error, so days!=$today fired on the wrong entities.
severity: significant
resolution: The engine binds the variable to its clock, and Match returns an error for an unbound one. TestEngine_WhenCondition_DateListVariable.
status: addressed
---
