---
id: RR-015EGZ8
type: review-response
title: 'The Link header can be too long for a proxy'
finding: 'Each link repeats the query of the request, so the header grows to several times its length.'
severity: significant
resolution: 'A header over 2 KB is left out. meta and the X-headers still hold the paging facts. Pinned by TestPaginationLinks_LeavesOutALongHeader.'
status: addressed
---
