---
id: RR-RKM5MKV
type: review-response
title: Read-then-write transaction can fail on lock upgrade
finding: A deferred transaction that reads and then writes can fail with SQLITE_BUSY.
severity: minor
resolution: Rename is one UPDATE with NOT EXISTS.
status: addressed
---
