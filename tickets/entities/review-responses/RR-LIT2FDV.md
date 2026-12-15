---
id: RR-LIT2FDV
type: review-response
title: 'A filter value that is not text gives a 500 on a plain list read'
finding: 'Only the query reads check the text of a value.'
severity: minor
resolution: 'The field gate checks it for every list read, and the list, export and search routes when they parse the request. Pinned by TestListReads_RefuseAnUnusableQuery. Also in released routes: BUG-PNSQUSJ.'
status: addressed
---
