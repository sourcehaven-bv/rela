---
id: RR-X69NDNA
type: review-response
title: attr_list injection via changelog text and tag
finding: '# { } were not escaped and the tag was unvalidated, so attr_list could add event handlers (CISO review)'
severity: significant
resolution: 'Escape # { } in entries; skip releases whose tag does not match ^v[0-9A-Za-z.-]+$'
status: addressed
---
