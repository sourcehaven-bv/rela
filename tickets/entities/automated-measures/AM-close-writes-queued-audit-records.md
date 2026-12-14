---
id: AM-close-writes-queued-audit-records
type: automated-measure
title: Closing the services or stopping the server writes the queued audit records
description: TestCloseWritesQueuedAuditRecords and TestServerClose_WritesQueuedAuditRecords queue 500 audit records, close, and count them after a new start. They fail when the database closes before the audit sink. TestMain_ClosesTheServicesOnStop stops the server through its entry point and fails when the server does not close its services.
kind: test
location: internal/appbuild/auditlog_close_test.go; pkg/relaserver/close_sqlite_test.go
status: active
---
