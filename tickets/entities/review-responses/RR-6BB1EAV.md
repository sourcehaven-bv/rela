---
id: RR-6BB1EAV
type: review-response
title: Go path loads every hit before the cap
finding: executeQueryCut read every matching row before the 20,000 check.
severity: significant
resolution: 'Non-free-text Go-path reads use firstN = cap+1, so at most 20,001 rows are read (a query with a sort: clause or without type: is bounded too, see RR-PM5N7LG).'
status: addressed
---
