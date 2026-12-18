---
id: RR-HRYNT8J
type: review-response
title: 'The strict parse looks for query_id in the raw text only'
finding: 'A request that writes query_id in another spelling is parsed the old way.'
severity: minor
resolution: 'Every typed list read is parsed strictly, so the spelling does not matter. Pinned by TestQueryRows_RefusesUndeclared.'
status: addressed
---
