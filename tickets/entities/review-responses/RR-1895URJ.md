---
id: RR-1895URJ
type: review-response
title: Row-reference fix missed the web API
finding: rowToCreate returns nil on a handle that is not field gated, and the web API's row refs go through the transport gate with the caller-only row.
severity: significant
resolution: 'checkNewRowRefs builds the row with newRow on every handle and passes it to checkRowRefRules and to the transport gate. Router test: a rows reference.'
status: addressed
---
