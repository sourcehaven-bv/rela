---
id: RR-1MSSUWT
type: review-response
title: A stored marker does not prove that no earlier record was dropped
finding: The sink drops a batch after 8 failed attempts and goes on. The marker can then be stored while an earlier record is missing.
severity: minor
resolution: The doc comment of AuditRecords names this exception. The sink logs audit.write_failed when it happens.
status: addressed
---
