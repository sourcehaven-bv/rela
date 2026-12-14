---
id: RR-U59ERMI
type: review-response
title: 'The sort of a request can repeat a property without a limit'
finding: 'Each repeat adds work for every row. PostgreSQL refuses a query with too many sort expressions, which gives a 500.'
severity: significant
resolution: 'Every list read drops the repeats, because a configured sort can contain one, and refuses more than 100 properties. q has at most 1,000 characters on the new route. Pinned by TestQueryRows_Limits, TestQuerySort_RepeatedProperty, TestParseSortParam_RepeatedProperty and TestListSort_IsBounded. Also in released routes: BUG-KEHU9FP.'
status: addressed
---
