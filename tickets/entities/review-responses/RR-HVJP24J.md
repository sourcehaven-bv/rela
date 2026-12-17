---
id: RR-HVJP24J
type: review-response
title: Statement timeout becomes a 500
finding: pg statement_timeout and the SQLite call limit return an error that maps to 500.
severity: minor
reason: 'Shared with roll-up conditions answered by the store: no backend exposes a timeout sentinel yet. Docs say a timeout is an error; a cross-backend sentinel is separate work.'
status: deferred
---
