---
id: RR-VJRJU7E
type: review-response
title: Per-row write verdicts on list pages become N+1
finding: _actions and views authorize writes per row; a store query per conditional role per row violates collection-reads. Prime row-condition verdicts per page.
severity: significant
resolution: PrimeLocalRoles reads the conditions of a page in one batch. TestQueryBudget_ListPageRowGrantsIsSizeIndependent at 10 and 50 rows.
status: addressed
---
