---
id: RR-VB7QIIC
type: review-response
title: Test gaps in reservation races
finding: No test runs the reaper and the claim truly concurrently\; old-binary identical re-attach was not pinned.
severity: minor
resolution: TestOlderBinaryWritesClearObjectGen now pins the identical re-attach. The reaper and claim both delete the same row, which PostgreSQL serializes\; the reaped-first order is covered by TestExpiredReservationFailsTheWrite and the claim-first order by every attach.
status: addressed
---
