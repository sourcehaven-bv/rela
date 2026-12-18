---
id: RR-BF3W47N
type: review-response
title: 'Security review: refused delete previews are not logged'
finding: PreviewDelete answers whether a delete is possible without a denied-write record, so a caller can ask without a trace.
severity: minor
reason: Nothing calls PreviewDelete yet. Its doc says that the caller limits the rate and logs refusals. TKT-45J3MAF adds the HTTP API and holds this as a requirement.
status: deferred
---
