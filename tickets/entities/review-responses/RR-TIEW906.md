---
id: RR-TIEW906
type: review-response
title: 'Links of a page lose the selection of the request'
finding: 'addPaginationLinks writes only page and per_page, so rel=next of a filtered read gives unfiltered rows. A query with one type links to the read of the whole type.'
severity: significant
resolution: 'Each link repeats the path and the query of the request with another page. A header over 2 KB is left out. Pinned by TestPaginationLinks_KeepTheSelection and, for as_of, TestQueryRows_AsOf. Released routes had the same defect: BUG-ZH2W6CM.'
status: addressed
---
