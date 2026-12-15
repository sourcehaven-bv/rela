---
id: RR-5AOX24Z
type: review-response
title: 'A query whose own sort repeats a property is refused when a client sends the sort back'
finding: 'The configuration accepts such a sort, and rela-sail sends it with query_id.'
severity: significant
resolution: 'A query read drops the repeats, as a plain list does; the first one wins. Pinned by TestQuerySort_RepeatedProperty.'
status: addressed
---
