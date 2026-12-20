---
id: RR-D8W20GO
type: review-response
title: No sort-key cap on search
finding: The list gate caps sort keys at maxSortKeys; search had none.
severity: minor
resolution: gateSearchQuery refuses more than maxSortKeys sort clauses with errBadFilter.
status: addressed
---
