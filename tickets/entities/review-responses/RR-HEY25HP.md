---
id: RR-HEY25HP
type: review-response
title: 'A parameter that cannot be parsed is dropped'
finding: 'url.URL.Query leaves out a part it cannot parse, so a malformed param gives unfiltered rows.'
severity: minor
resolution: 'The new route and a typed read that names query_id parse the query strictly and answer 400. Pinned by TestQueryRows_RefusesUndeclared.'
status: addressed
---
