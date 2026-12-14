---
id: RR-HEY25HP
type: review-response
title: 'A parameter that cannot be parsed is dropped'
finding: 'url.URL.Query leaves out a part it cannot parse, so a malformed param gives unfiltered rows.'
severity: minor
resolution: 'The list routes, the list export and the search parse the query strictly and answer 400. Pinned by TestQueryRows_RefusesUndeclared and TestListReads_RefuseAnUnusableQuery.'
status: addressed
---
