---
id: RR-7MNVG09
type: review-response
title: A single-store rela-server never closes its services
finding: The server returned after the HTTP shutdown without closing its services, so queued audit records were lost and nothing was logged.
severity: significant
resolution: The server closes the serving generation after the listener has stopped. Tested in TestServerClose_WritesQueuedAuditRecords and with a real server.
status: addressed
---
