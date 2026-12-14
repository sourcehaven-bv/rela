---
id: RR-PPWBM2U
type: review-response
title: 'A read of several types runs the text search once per type'
finding: 'Each search covers the whole index, so the cost of a request grows with its types. A search with a count per group ran twice.'
severity: significant
resolution: 'A request runs one search and divides the admitted matches by type, with the limit of 1,000 per type. Pinned by TestTextSearch_RunsOncePerRequest, TestTextSearch_LimitsEachType and LimitPerTypeEqualsOneSearchPerType in the search conformance suite.'
status: addressed
---
