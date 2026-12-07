---
id: RR-119NQPL
type: review-response
title: Concurrency test can pass without dedup
finding: The test relied on a sleep; a late follower could hit the cache.
severity: minor
resolution: The cache counts waiters; the test waits until every follower waits before release; no sleep.
status: addressed
---
