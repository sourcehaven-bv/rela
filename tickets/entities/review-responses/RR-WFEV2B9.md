---
id: RR-WFEV2B9
type: review-response
title: Collector isolation level not pinned
finding: Under a repeatable read default the snapshot predates the lock, so the reference check could miss a row committed before the lock was granted.
severity: minor
resolution: collectBatch runs SET TRANSACTION ISOLATION LEVEL READ COMMITTED first.
status: addressed
---
